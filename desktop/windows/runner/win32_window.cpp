#include <windowsx.h>

#include "win32_window.h"

#include <dwmapi.h>
#include <flutter_windows.h>

#include "resource.h"

namespace {

/// Window attribute that enables dark mode window decorations.
///
/// Redefined in case the developer's machine has a Windows SDK older than
/// version 10.0.22000.0.
/// See: https://docs.microsoft.com/windows/win32/api/dwmapi/ne-dwmapi-dwmwindowattribute
#ifndef DWMWA_USE_IMMERSIVE_DARK_MODE
#define DWMWA_USE_IMMERSIVE_DARK_MODE 20
#endif

constexpr const wchar_t kWindowClassName[] = L"FLUTTER_RUNNER_WIN32_WINDOW";

/// Registry key for app theme preference.
///
/// A value of 0 indicates apps should use dark mode. A non-zero or missing
/// value indicates apps should use light mode.
constexpr const wchar_t kGetPreferredBrightnessRegKey[] =
  L"Software\\Microsoft\\Windows\\CurrentVersion\\Themes\\Personalize";
constexpr const wchar_t kGetPreferredBrightnessRegValue[] = L"AppsUseLightTheme";

// The number of Win32Window objects that currently exist.
static int g_active_window_count = 0;

using EnableNonClientDpiScaling = BOOL __stdcall(HWND hwnd);

// Scale helper to convert logical scaler values to physical using passed in
// scale factor
int Scale(int source, double scale_factor) {
  return static_cast<int>(source * scale_factor);
}

// Borderless custom frame (rossy/borderless-window style).
//
// The window keeps WS_OVERLAPPEDWINDOW (incl. WS_THICKFRAME), so native
// resize hit-testing, DWM shadow, snap layouts and min/max animations keep
// working. Returning 0 from WM_NCCALCSIZE makes the client area cover the
// whole window, so no caption or border is drawn; the Dart side draws its
// own title bar. When maximized, the client rect is expanded back over the
// invisible resize borders so content is not cut off and does not bleed
// under the taskbar.
void AdjustMaximizedClientRect(NCCALCSIZE_PARAMS* params) {
  HMONITOR monitor =
      MonitorFromRect(&params->rgrc[0], MONITOR_DEFAULTTONEAREST);
  if (!monitor) {
    return;
  }
  MONITORINFO info;
  info.cbSize = sizeof(info);
  if (!GetMonitorInfo(monitor, &info)) {
    return;
  }
  LONG l = params->rgrc[0].left - info.rcWork.left;
  LONG t = params->rgrc[0].top - info.rcWork.top;
  params->rgrc[0].left -= l;
  params->rgrc[0].top -= t;
  params->rgrc[0].right += l;
  params->rgrc[0].bottom += t;
}

// Dynamically loads the |EnableNonClientDpiScaling| from the User32 module.
// This API is only needed for PerMonitor V1 awareness mode.
void EnableFullDpiSupportIfAvailable(HWND hwnd) {
  HMODULE user32_module = LoadLibraryA("User32.dll");
  if (!user32_module) {
    return;
  }
  auto enable_non_client_dpi_scaling =
      reinterpret_cast<EnableNonClientDpiScaling*>(
          GetProcAddress(user32_module, "EnableNonClientDpiScaling"));
  if (enable_non_client_dpi_scaling != nullptr) {
    enable_non_client_dpi_scaling(hwnd);
  }
  FreeLibrary(user32_module);
}

// Resize hit-testing for the borderless frame (local patch 0002).
//
// Returning 0 from WM_NCCALCSIZE above removes the non-client frame, so
// DefWindowProc never sees a border to hit-test and every point becomes
// HTCLIENT: the window cannot be resized by dragging its edges. The
// "native resize hit-testing keeps working" claim in the comment above is
// false without this. Returns a HT* edge/corner code when |lparam|'s screen
// point lies within the system resize border of |hwnd|'s outer rect, or
// HTNOWHERE when it is inside the client area.
LRESULT HitTestResizeBorder(HWND hwnd, LPARAM lparam) {
  if (IsZoomed(hwnd)) {
    return HTNOWHERE;
  }
  RECT frame;
  GetWindowRect(hwnd, &frame);
  const POINT pt = {GET_X_LPARAM(lparam), GET_Y_LPARAM(lparam)};
  // Windows only defines SM_CXPADDEDBORDER (92); vertical uses the same value.
  const int border_x =
      GetSystemMetrics(SM_CXSIZEFRAME) + GetSystemMetrics(SM_CXPADDEDBORDER);
  const int border_y =
      GetSystemMetrics(SM_CYSIZEFRAME) + GetSystemMetrics(SM_CXPADDEDBORDER);
  // The system frame (4px + padded border) is too thin to hit reliably once
  // the caption is gone: at 150% DPI it is about 5 logical px. Floor it at 12
  // physical px (about 8 logical px, the stock 100%-DPI frame) so the band is
  // grabbable without eating clicks inside the client area.
  constexpr int kMinBorder = 12;
  const int bx = border_x < kMinBorder ? kMinBorder : border_x;
  const int by = border_y < kMinBorder ? kMinBorder : border_y;
  const bool left = pt.x < frame.left + bx;
  const bool right = pt.x >= frame.right - bx;
  const bool top = pt.y < frame.top + by;
  const bool bottom = pt.y >= frame.bottom - by;
  if (top && left) return HTTOPLEFT;
  if (top && right) return HTTOPRIGHT;
  if (bottom && left) return HTBOTTOMLEFT;
  if (bottom && right) return HTBOTTOMRIGHT;
  if (left) return HTLEFT;
  if (right) return HTRIGHT;
  if (top) return HTTOP;
  if (bottom) return HTBOTTOM;
  return HTNOWHERE;
}

// The Flutter view is a child HWND that covers the whole top-level window,
// so WM_NCHITTEST for the edge band is delivered to the child first and its
// wndproc answers HTCLIENT, which stops the routing: the top-level handler
// never sees it and the cursor never becomes a resize arrow. Subclassing the
// child and answering HTTRANSPARENT for the edge band makes user32 continue
// the hit-test with the parent (top-level), whose WM_NCHITTEST handler maps
// the band to the resize codes (local patch 0002).
WNDPROC g_child_window_proc = nullptr;

LRESULT CALLBACK ChildWindowProc(HWND hwnd, UINT message, WPARAM wparam,
                                 LPARAM lparam) noexcept {
  if (message == WM_NCHITTEST && g_child_window_proc != nullptr) {
    HWND parent = GetParent(hwnd);
    if (parent != nullptr && HitTestResizeBorder(parent, lparam) != HTNOWHERE) {
      return HTTRANSPARENT;
    }
  }
  return CallWindowProc(g_child_window_proc, hwnd, message, wparam, lparam);
}

}  // namespace

// Manages the Win32Window's window class registration.
class WindowClassRegistrar {
 public:
  ~WindowClassRegistrar() = default;

  // Returns the singleton registrar instance.
  static WindowClassRegistrar* GetInstance() {
    if (!instance_) {
      instance_ = new WindowClassRegistrar();
    }
    return instance_;
  }

  // Returns the name of the window class, registering the class if it hasn't
  // previously been registered.
  const wchar_t* GetWindowClass();

  // Unregisters the window class. Should only be called if there are no
  // instances of the window.
  void UnregisterWindowClass();

 private:
  WindowClassRegistrar() = default;

  static WindowClassRegistrar* instance_;

  bool class_registered_ = false;
};

WindowClassRegistrar* WindowClassRegistrar::instance_ = nullptr;

const wchar_t* WindowClassRegistrar::GetWindowClass() {
  if (!class_registered_) {
    WNDCLASS window_class{};
    window_class.hCursor = LoadCursor(nullptr, IDC_ARROW);
    window_class.lpszClassName = kWindowClassName;
    window_class.style = CS_HREDRAW | CS_VREDRAW;
    window_class.cbClsExtra = 0;
    window_class.cbWndExtra = 0;
    window_class.hInstance = GetModuleHandle(nullptr);
    window_class.hIcon =
        LoadIcon(window_class.hInstance, MAKEINTRESOURCE(IDI_APP_ICON));
    window_class.hbrBackground = 0;
    window_class.lpszMenuName = nullptr;
    window_class.lpfnWndProc = Win32Window::WndProc;
    RegisterClass(&window_class);
    class_registered_ = true;
  }
  return kWindowClassName;
}

void WindowClassRegistrar::UnregisterWindowClass() {
  UnregisterClass(kWindowClassName, nullptr);
  class_registered_ = false;
}

Win32Window::Win32Window() {
  ++g_active_window_count;
}

Win32Window::~Win32Window() {
  --g_active_window_count;
  Destroy();
}

bool Win32Window::Create(const std::wstring& title,
                         const Point& origin,
                         const Size& size) {
  Destroy();

  const wchar_t* window_class =
      WindowClassRegistrar::GetInstance()->GetWindowClass();

  const POINT target_point = {static_cast<LONG>(origin.x),
                              static_cast<LONG>(origin.y)};
  HMONITOR monitor = MonitorFromPoint(target_point, MONITOR_DEFAULTTONEAREST);
  UINT dpi = FlutterDesktopGetDpiForMonitor(monitor);
  double scale_factor = dpi / 96.0;

  HWND window = CreateWindow(
      window_class, title.c_str(), WS_OVERLAPPEDWINDOW,
      Scale(origin.x, scale_factor), Scale(origin.y, scale_factor),
      Scale(size.width, scale_factor), Scale(size.height, scale_factor),
      nullptr, nullptr, GetModuleHandle(nullptr), this);

  if (!window) {
    return false;
  }

  UpdateTheme(window);

  return OnCreate();
}

bool Win32Window::Show() {
  return ShowWindow(window_handle_, SW_SHOWNORMAL);
}

// static
LRESULT CALLBACK Win32Window::WndProc(HWND const window,
                                      UINT const message,
                                      WPARAM const wparam,
                                      LPARAM const lparam) noexcept {
  if (message == WM_NCCREATE) {
    auto window_struct = reinterpret_cast<CREATESTRUCT*>(lparam);
    SetWindowLongPtr(window, GWLP_USERDATA,
                     reinterpret_cast<LONG_PTR>(window_struct->lpCreateParams));

    auto that = static_cast<Win32Window*>(window_struct->lpCreateParams);
    EnableFullDpiSupportIfAvailable(window);
    that->window_handle_ = window;
  } else if (Win32Window* that = GetThisFromHandle(window)) {
    return that->MessageHandler(window, message, wparam, lparam);
  }

  return DefWindowProc(window, message, wparam, lparam);
}

LRESULT
Win32Window::MessageHandler(HWND hwnd,
                            UINT const message,
                            WPARAM const wparam,
                            LPARAM const lparam) noexcept {
  switch (message) {
    case WM_NCCALCSIZE: {
      if (!wparam) {
        break;
      }
      if (IsZoomed(hwnd)) {
        AdjustMaximizedClientRect(
            reinterpret_cast<NCCALCSIZE_PARAMS*>(lparam));
      }
      // Client area covers the whole window: no visible caption or border,
      // native resize/shadow/snap/animations intact (WS_THICKFRAME kept).
      return 0;
    }

    // Returning 0 from WM_NCCALCSIZE above removes the non-client frame, so
    // DefWindowProc never sees a border to hit-test: every point becomes
    // HTCLIENT and the window cannot be resized by dragging its edges. The
    // "native resize hit-testing keeps working" claim in the comment above is
    // false without this handler. Map the outer frame band back to the
    // resize cursors (local patch 0002). The Flutter child window is
    // subclassed in SetChildContent to answer HTTRANSPARENT for the same band
    // so the hit-test reaches this handler.
    case WM_NCHITTEST: {
      const LRESULT border = HitTestResizeBorder(hwnd, lparam);
      if (border != HTNOWHERE) {
        return border;
      }
      break;
    }

    case WM_DESTROY:
      window_handle_ = nullptr;
      Destroy();
      if (quit_on_close_) {
        PostQuitMessage(0);
      }
      return 0;

    case WM_DPICHANGED: {
      auto newRectSize = reinterpret_cast<RECT*>(lparam);
      LONG newWidth = newRectSize->right - newRectSize->left;
      LONG newHeight = newRectSize->bottom - newRectSize->top;

      SetWindowPos(hwnd, nullptr, newRectSize->left, newRectSize->top, newWidth,
                   newHeight, SWP_NOZORDER | SWP_NOACTIVATE);

      return 0;
    }
    case WM_SIZE: {
      RECT rect = GetClientArea();
      if (child_content_ != nullptr) {
        // Size and position the child window.
        MoveWindow(child_content_, rect.left, rect.top, rect.right - rect.left,
                   rect.bottom - rect.top, TRUE);
      }
      return 0;
    }

    case WM_ACTIVATE:
      if (child_content_ != nullptr) {
        SetFocus(child_content_);
      }
      return 0;

    case WM_DWMCOLORIZATIONCOLORCHANGED:
      UpdateTheme(hwnd);
      return 0;
  }

  return DefWindowProc(window_handle_, message, wparam, lparam);
}

void Win32Window::Destroy() {
  OnDestroy();

  if (window_handle_) {
    DestroyWindow(window_handle_);
    window_handle_ = nullptr;
  }
  if (g_active_window_count == 0) {
    WindowClassRegistrar::GetInstance()->UnregisterWindowClass();
  }
}

Win32Window* Win32Window::GetThisFromHandle(HWND const window) noexcept {
  return reinterpret_cast<Win32Window*>(
      GetWindowLongPtr(window, GWLP_USERDATA));
}

void Win32Window::SetChildContent(HWND content) {
  child_content_ = content;
  SetParent(content, window_handle_);
  RECT frame = GetClientArea();

  MoveWindow(content, frame.left, frame.top, frame.right - frame.left,
             frame.bottom - frame.top, true);

  // Local patch 0002: the child covers the whole window, so edge hit-tests
  // must pass through it to the top-level handler. See ChildWindowProc.
  if (g_child_window_proc == nullptr) {
    g_child_window_proc = reinterpret_cast<WNDPROC>(
        SetWindowLongPtr(content, GWLP_WNDPROC,
                         reinterpret_cast<LONG_PTR>(&ChildWindowProc)));
  }

  SetFocus(child_content_);
}

RECT Win32Window::GetClientArea() {
  RECT frame;
  GetClientRect(window_handle_, &frame);
  return frame;
}

HWND Win32Window::GetHandle() {
  return window_handle_;
}

void Win32Window::SetQuitOnClose(bool quit_on_close) {
  quit_on_close_ = quit_on_close;
}

bool Win32Window::OnCreate() {
  // No-op; provided for subclasses.
  return true;
}

void Win32Window::OnDestroy() {
  // No-op; provided for subclasses.
}

void Win32Window::UpdateTheme(HWND const window) {
  DWORD light_mode;
  DWORD light_mode_size = sizeof(light_mode);
  LSTATUS result = RegGetValue(HKEY_CURRENT_USER, kGetPreferredBrightnessRegKey,
                               kGetPreferredBrightnessRegValue,
                               RRF_RT_REG_DWORD, nullptr, &light_mode,
                               &light_mode_size);

  if (result == ERROR_SUCCESS) {
    BOOL enable_dark_mode = light_mode == 0;
    DwmSetWindowAttribute(window, DWMWA_USE_IMMERSIVE_DARK_MODE,
                          &enable_dark_mode, sizeof(enable_dark_mode));
  }
}
