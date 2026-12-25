import 'package:flutter/material.dart';

/// Vela 设计 token（对齐 web 端 theme.css / 12-frontend.md §2）。
class VelaColors {
  static const bg = Color(0xFF0A0A0A);
  static const surface = Color(0xFF141414);
  static const surface2 = Color(0xFF1E1E1E);
  static const fg = Color(0xFFF0F0F0);
  static const muted = Color(0xFF9A9A9A);
  static const dim = Color(0xFF5C5C5C);
  static const accent = Color(0xFFE50914);
  static const line = Color(0xFF222222);
  static const border = Color(0xFF333333);
}

ThemeData buildVelaTheme() {
  const scheme = ColorScheme.dark(
    primary: VelaColors.accent,
    onPrimary: Colors.white,
    secondary: VelaColors.accent,
    onSecondary: Colors.white,
    surface: VelaColors.surface,
    onSurface: VelaColors.fg,
    onSurfaceVariant: VelaColors.muted,
    outline: VelaColors.border,
  );
  return ThemeData(
    useMaterial3: true,
    brightness: Brightness.dark,
    colorScheme: scheme,
    scaffoldBackgroundColor: VelaColors.bg,
    canvasColor: VelaColors.bg,
    dividerColor: VelaColors.line,
    fontFamilyFallback: const [
      'Microsoft YaHei',
      'PingFang SC',
      'Noto Sans SC',
      'sans-serif',
    ],
    textTheme: const TextTheme(
      titleLarge: TextStyle(
        fontSize: 20,
        fontWeight: FontWeight.w700,
        color: VelaColors.fg,
      ),
      titleMedium: TextStyle(
        fontSize: 16,
        fontWeight: FontWeight.w600,
        color: VelaColors.fg,
      ),
      bodyMedium: TextStyle(fontSize: 14, color: VelaColors.fg),
      bodySmall: TextStyle(fontSize: 12, color: VelaColors.muted),
      labelMedium: TextStyle(fontSize: 13, color: VelaColors.muted),
    ),
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: VelaColors.surface2,
      hintStyle: const TextStyle(color: VelaColors.dim),
      contentPadding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      border: OutlineInputBorder(
        borderRadius: BorderRadius.circular(8),
        borderSide: const BorderSide(color: VelaColors.border),
      ),
      enabledBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(8),
        borderSide: const BorderSide(color: VelaColors.border),
      ),
      focusedBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(8),
        borderSide: const BorderSide(color: VelaColors.accent),
      ),
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        backgroundColor: VelaColors.accent,
        foregroundColor: Colors.white,
        padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 14),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(8)),
        textStyle: const TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
      ),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(
        foregroundColor: VelaColors.fg,
        side: const BorderSide(color: VelaColors.border),
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(8)),
      ),
    ),
    textButtonTheme: TextButtonThemeData(
      style: TextButton.styleFrom(foregroundColor: VelaColors.fg),
    ),
    snackBarTheme: const SnackBarThemeData(
      backgroundColor: VelaColors.surface2,
      contentTextStyle: TextStyle(color: VelaColors.fg),
    ),
    progressIndicatorTheme: const ProgressIndicatorThemeData(
      color: VelaColors.accent,
    ),
  );
}
