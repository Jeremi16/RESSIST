package id.ac.itera.ressist.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import id.ac.itera.ressist.data.TextSize
import id.ac.itera.ressist.data.ThemeMode
import id.ac.itera.ressist.data.ThemePrefs
import org.koin.compose.koinInject

/**
 * Palet brand Ressist — satu identitas dengan logo:
 * Putih #FFFFFF · Biru Tua #0059D0 (primer) · Biru Muda #60A8F8 (aksen).
 * Mode gelap memakai palet biru-abu terpisah (Night*). Hijau/merah
 * fungsional dipertahankan.
 */
val BrandBlue = Color(0xFF0059D0)
val BrandBlueDark = Color(0xFF0043A5)
val BrandSky = Color(0xFF60A8F8)
val BrandTintLight = Color(0xFFEAF2FE) // sky ±12% di atas putih — pill/opsi
val BrandContainerLight = Color(0xFFDCE9FD) // sky ±20% — container aksen

val NightInk = Color(0xFF101820)
val NightSlate = Color(0xFF354B60)
val NightSteel = Color(0xFF7394AC)
val NightMist = Color(0xFFB8D0DE)
val NightSnow = Color(0xFFF0F5F7)

private fun lightScheme() = lightColorScheme(
    primary = BrandBlue,
    onPrimary = Color.White,
    primaryContainer = BrandContainerLight,
    onPrimaryContainer = BrandBlueDark,
    secondary = BrandBlueDark,
    onSecondary = Color.White,
    secondaryContainer = BrandContainerLight,
    onSecondaryContainer = BrandBlueDark,
    background = Color.White,
    onBackground = Color.Black,
    surface = Color.White,
    onSurface = Color.Black,
    surfaceVariant = BrandTintLight,
    onSurfaceVariant = Color(0x99000000), // black 60% — teks sekunder
    surfaceContainerLowest = Color.White,
    surfaceContainerLow = Color(0xFFF7FAFF),
    surfaceContainer = Color(0xFFF2F7FF),
    surfaceContainerHigh = Color(0xFFF7FAFF),
    surfaceContainerHighest = BrandContainerLight,
    outline = Color(0x4D0059D0), // brand 30% — border tombol/field
    outlineVariant = Color(0x1F0059D0),
    error = Color(0xFFDC2626),
    errorContainer = Color(0xFFFEF2F2),
    onErrorContainer = Color(0xFF991B1B),
    tertiary = Color(0xFF047857), // hijau Classroom/sukses
    tertiaryContainer = Color(0xFFECFDF5),
    inverseSurface = Color(0xFF12294A), // snackbar
    inverseOnSurface = Color.White,
)

private fun darkScheme(pureBlack: Boolean) = darkColorScheme(
    primary = NightSteel,
    onPrimary = NightInk,
    primaryContainer = NightSlate,
    onPrimaryContainer = NightSnow,
    secondary = NightMist,
    onSecondary = NightInk,
    secondaryContainer = NightSlate,
    onSecondaryContainer = NightSnow,
    background = if (pureBlack) Color.Black else NightInk,
    onBackground = NightSnow,
    surface = if (pureBlack) Color(0xFF0B1015) else Color(0xFF1B2835),
    onSurface = NightSnow,
    surfaceVariant = if (pureBlack) Color(0xFF1A252F) else Color(0xFF304355),
    onSurfaceVariant = NightMist,
    surfaceContainerLowest = NightInk,
    surfaceContainerLow = if (pureBlack) Color(0xFF10171E) else Color(0xFF1B2835),
    surfaceContainer = if (pureBlack) Color(0xFF10171E) else Color(0xFF1F2E3C),
    surfaceContainerHigh = if (pureBlack) Color(0xFF141D25) else Color(0xFF233443),
    surfaceContainerHighest = if (pureBlack) Color(0xFF1A252F) else Color(0xFF304355),
    outline = Color(0x80B8D0DE),
    outlineVariant = Color(0x33B8D0DE),
    error = Color(0xFFFF9C9C),
    onError = Color(0xFF3B1212),
    errorContainer = Color(0xFF3B1212),
    onErrorContainer = Color(0xFFFECACA),
    tertiary = Color(0xFF86E8C0),
    tertiaryContainer = Color(0xFF064E3B),
    inverseSurface = NightMist, // snackbar
    inverseOnSurface = NightInk,
)

/** Warna di luar slot Material 3: latar gradien, kartu kaca, kartu progres, ikon. */
@Immutable
data class RessistColors(
    val isDark: Boolean,
    /** Hitam pekat: latar polos tanpa gradien. */
    val flat: Boolean,
    val backdrop: List<Color>,
    val glow: Color,
    val glassStart: Color,
    val glassEnd: Color,
    val glassEdge: Color,
    val navBar: Color,
    val hero: List<Color>,
    val onHero: Color,
    val heroHill: Color,
    val heroBadge: Color,
    val onHeroBadge: Color,
    val tint: Color,
    val onTint: Color,
    val late: Color,
    val upcoming: Color,
    val done: Color,
    val total: Color,
    val avatar: List<Color>,
)

private val LightColors = RessistColors(
    isDark = false,
    flat = false,
    backdrop = listOf(Color.White, BrandTintLight, BrandContainerLight),
    glow = Color(0xFFCFE1FD),
    glassStart = Color.White.copy(alpha = 0.88f),
    glassEnd = Color.White.copy(alpha = 0.62f),
    glassEdge = Color.White,
    navBar = Color.White,
    hero = listOf(BrandBlueDark, BrandBlue, Color(0xFF2E7BE4)),
    onHero = Color.White,
    heroHill = BrandSky,
    heroBadge = Color.White,
    onHeroBadge = BrandBlueDark,
    tint = BrandBlue.copy(alpha = 0.10f),
    onTint = BrandBlue,
    late = Color(0xFFDC2626),
    upcoming = Color(0xFF1F7BEF),
    done = Color(0xFF059669),
    total = BrandBlueDark,
    avatar = listOf(BrandSky, BrandBlueDark),
)

private fun darkColors(pureBlack: Boolean) = RessistColors(
    isDark = true,
    flat = pureBlack,
    backdrop = listOf(NightSlate, Color(0xFF1B2835), NightInk),
    glow = NightSteel.copy(alpha = 0.6f),
    glassStart = if (pureBlack) Color(0xFF10171E) else Color(0xCC243443),
    glassEnd = if (pureBlack) Color(0xFF10171E) else Color(0xBD182430),
    glassEdge = NightMist.copy(alpha = 0.24f),
    navBar = if (pureBlack) Color(0xFF10171E) else Color(0xFF1E2C3A),
    hero = listOf(Color(0xFF2B3E50), NightSlate, Color(0xFF57738A)),
    onHero = NightSnow,
    heroHill = NightMist,
    heroBadge = NightSnow,
    onHeroBadge = NightInk,
    tint = NightMist.copy(alpha = 0.16f),
    onTint = NightMist,
    late = Color(0xFFFF9C9C),
    upcoming = Color(0xFFDCEAF3),
    done = Color(0xFF86E8C0),
    total = Color(0xFFA9CBE2),
    avatar = listOf(NightMist, NightSteel),
)

private val LocalRessistColors = staticCompositionLocalOf { LightColors }

object RessistTheme {
    val colors: RessistColors
        @Composable @ReadOnlyComposable get() = LocalRessistColors.current
}

val RessistShapes = Shapes(
    small = RoundedCornerShape(12.dp),
    medium = RoundedCornerShape(20.dp),
    large = RoundedCornerShape(24.dp),
    extraLarge = RoundedCornerShape(28.dp),
)

/**
 * Tema aplikasi — bahasa visual brand Ressist:
 * latar gradien lembut, kartu kaca, primer biru tua #0059D0 (terang) atau
 * biru baja #7394AC (gelap). Mode dibaca dari [ThemePrefs] (Sistem/Terang/Gelap).
 */
@Composable
fun RessistTheme(content: @Composable () -> Unit) {
    val prefs: ThemePrefs = koinInject()
    val mode by prefs.mode.collectAsStateWithLifecycle(initialValue = ThemeMode.SYSTEM)
    val pureBlack by prefs.pureBlack.collectAsStateWithLifecycle(initialValue = false)
    val textSize by prefs.textSize.collectAsStateWithLifecycle(initialValue = TextSize.NORMAL)

    val dark = when (mode) {
        ThemeMode.LIGHT -> false
        ThemeMode.DARK -> true
        ThemeMode.SYSTEM -> isSystemInDarkTheme()
    }
    val scheme = remember(dark, pureBlack) { if (dark) darkScheme(pureBlack) else lightScheme() }
    val colors = remember(dark, pureBlack) { if (dark) darkColors(pureBlack) else LightColors }

    // Ukuran teks Besar → skala font 1.15x.
    val density = LocalDensity.current
    val scaled = if (textSize == TextSize.LARGE) {
        Density(density.density, density.fontScale * 1.15f)
    } else {
        density
    }

    CompositionLocalProvider(LocalDensity provides scaled, LocalRessistColors provides colors) {
        MaterialTheme(
            colorScheme = scheme,
            shapes = RessistShapes,
            content = content,
        )
    }
}
