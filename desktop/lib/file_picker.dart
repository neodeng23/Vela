import 'dart:io';

/// Opens the OS native image picker (Windows PowerShell OpenFileDialog on the
/// Windows client; osascript on macOS for local development). Returns the
/// selected absolute path, or null when cancelled.
Future<String?> pickImageFile() async {
  try {
    if (Platform.isWindows) {
      const script = r'''
Add-Type -AssemblyName System.Windows.Forms
$d = New-Object System.Windows.Forms.OpenFileDialog
$d.Title = "选择图片"
$d.Filter = "图片|*.jpg;*.jpeg;*.png;*.webp;*.gif;*.bmp|所有文件|*.*"
if ($d.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { Write-Output $d.FileName }
''';
      final res = await Process.run('powershell.exe', [
        '-NoProfile',
        '-STA',
        '-Command',
        script,
      ]);
      final out = (res.stdout as String).trim();
      return out.isEmpty ? null : out.split('\r\n').last.trim();
    }
    if (Platform.isMacOS) {
      final res = await Process.run('osascript', [
        '-e',
        'POSIX path of (choose file with prompt "选择图片" of type {"public.image"})',
      ]);
      if (res.exitCode != 0) return null;
      final out = (res.stdout as String).trim();
      return out.isEmpty ? null : out;
    }
  } catch (_) {
    return null;
  }
  return null;
}
