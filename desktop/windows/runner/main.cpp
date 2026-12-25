#include <flutter/dart_project.h>
#include <flutter/flutter_view_controller.h>
#include <windows.h>

#include <filesystem>
#include <string>

#include "flutter_window.h"
#include "utils.h"

int APIENTRY wWinMain(_In_ HINSTANCE instance, _In_opt_ HINSTANCE prev,
                      _In_ wchar_t *command_line, _In_ int show_command) {
  // Keep every runtime write (Flutter engine temp, libmpv cache-on-disk,
  // child vela-server.exe) inside <exe dir>\vela-data\tmp instead of C:\Users\...\Temp.
  {
    wchar_t exe_path[MAX_PATH];
    const DWORD len = ::GetModuleFileNameW(nullptr, exe_path, MAX_PATH);
    if (len > 0 && len < MAX_PATH) {
      std::error_code ec;
      const auto tmp_dir =
          std::filesystem::path(exe_path).parent_path() / L"vela-data" / L"tmp";
      std::filesystem::create_directories(tmp_dir, ec);
      if (!ec) {
        const auto tmp_value = tmp_dir.wstring();
        ::SetEnvironmentVariableW(L"TMP", tmp_value.c_str());
        ::SetEnvironmentVariableW(L"TEMP", tmp_value.c_str());
        ::SetEnvironmentVariableW(L"TMPDIR", tmp_value.c_str());
      }
    }
  }

  // Attach to console when present (e.g., 'flutter run') or create a
  // new console when running with a debugger.
  if (!::AttachConsole(ATTACH_PARENT_PROCESS) && ::IsDebuggerPresent()) {
    CreateAndAttachConsole();
  }

  // Initialize COM, so that it is available for use in the library and/or
  // plugins.
  ::CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);

  flutter::DartProject project(L"data");
  project.set_impeller_switch(flutter::ImpellerSwitch::Disabled);

  std::vector<std::string> command_line_arguments =
      GetCommandLineArguments();

  project.set_dart_entrypoint_arguments(std::move(command_line_arguments));

  FlutterWindow window(project);
  Win32Window::Point origin(10, 10);
  Win32Window::Size size(1280, 800);
  if (!window.Create(L"Vela", origin, size)) {
    return EXIT_FAILURE;
  }
  window.SetQuitOnClose(true);

  ::MSG msg;
  while (::GetMessage(&msg, nullptr, 0, 0)) {
    ::TranslateMessage(&msg);
    ::DispatchMessage(&msg);
  }

  ::CoUninitialize();
  return EXIT_SUCCESS;
}
