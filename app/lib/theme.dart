import 'package:material_ui/material_ui.dart';

/// Warm neutrals with the orb's violet as the only accent. Colour roles:
/// surface = page, surfaceContainerLow = sidebar, surfaceContainerHigh = cards,
/// tertiary = needs your attention.
ThemeData kairoTheme(Brightness mode) {
  final dark = mode == Brightness.dark;
  final colors = dark
      ? const ColorScheme.dark(
          surface: Color(0xFF242321),
          surfaceContainerLow: Color(0xFF1C1B1A),
          surfaceContainer: Color(0xFF302F2C),
          surfaceContainerHigh: Color(0xFF302F2C),
          surfaceContainerHighest: Color(0xFF3B3936),
          onSurface: Color(0xFFEDEBE6),
          onSurfaceVariant: Color(0xFFA8A49B),
          outline: Color(0xFF55524C),
          outlineVariant: Color(0xFF3D3B37),
          primary: Color(0xFFA796F7),
          onPrimary: Color(0xFF1C1B1A),
          tertiary: Color(0xFFE5AE57),
          error: Color(0xFFF08A80),
        )
      : const ColorScheme.light(
          surface: Color(0xFFFAF9F6),
          surfaceContainerLow: Color(0xFFF2F0EA),
          surfaceContainer: Color(0xFFFFFFFF),
          surfaceContainerHigh: Color(0xFFFFFFFF),
          surfaceContainerHighest: Color(0xFFE9E6DE),
          onSurface: Color(0xFF23211E),
          onSurfaceVariant: Color(0xFF6B675F),
          outline: Color(0xFFBDB8AC),
          outlineVariant: Color(0xFFE0DCD3),
          primary: Color(0xFF6A53D6),
          onPrimary: Color(0xFFFFFFFF),
          tertiary: Color(0xFF8F5B00),
          error: Color(0xFFB3372B),
        );
  return ThemeData(
    brightness: mode,
    colorScheme: colors,
    scaffoldBackgroundColor: colors.surface,
    fontFamily: 'Inter',
    splashFactory: NoSplash.splashFactory,
    dividerTheme: DividerThemeData(color: colors.outlineVariant, space: 1, thickness: 1),
    snackBarTheme: const SnackBarThemeData(behavior: SnackBarBehavior.floating),
    popupMenuTheme: PopupMenuThemeData(
      color: colors.surfaceContainerHigh,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(12),
        side: BorderSide(color: colors.outlineVariant),
      ),
    ),
  );
}

const serif = 'SourceSerif4';

const mono = TextStyle(fontFamily: 'JetBrainsMono', fontSize: 13, height: 1.5);
