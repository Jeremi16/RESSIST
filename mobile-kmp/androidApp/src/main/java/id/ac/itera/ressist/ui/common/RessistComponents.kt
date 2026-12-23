package id.ac.itera.ressist.ui.common

import androidx.annotation.DrawableRes
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import id.ac.itera.ressist.domain.model.Assignment
import id.ac.itera.ressist.domain.model.CalendarEvent
import id.ac.itera.ressist.domain.time.formatTimeRemainingId
import id.ac.itera.ressist.ui.theme.NightInk
import id.ac.itera.ressist.ui.theme.RessistTheme
import kotlin.time.Clock
import kotlin.time.Instant
import kotlinx.datetime.TimeZone
import kotlinx.datetime.number
import kotlinx.datetime.toLocalDateTime
import java.time.LocalDate
import java.time.YearMonth
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.platform.LocalSoftwareKeyboardController

private val BULAN_PANJANG = arrayOf(
    "", "Januari", "Februari", "Maret", "April", "Mei", "Juni",
    "Juli", "Agustus", "September", "Oktober", "November", "Desember",
)
private val HARI_MINGGU_PERTAMA = arrayOf("Min", "Sen", "Sel", "Rab", "Kam", "Jum", "Sab")

/** Warna status fungsional (sama di terang/gelap, untuk titik kecil). */
val RessistGreen = Color(0xFF10B981)
val RessistRed = Color(0xFFEF4444)

/* ---------- Latar & jarak layar ---------- */

/** Tinggi bottom bar melayang; diisi MainScaffold, 0 di luar layar utama. */
val LocalBottomBarInset = staticCompositionLocalOf { 0.dp }

/** Padding isi layar: konten menggulir di belakang bottom bar melayang. */
@Composable
fun screenPadding(horizontal: Dp = 16.dp, top: Dp = 8.dp): PaddingValues = PaddingValues(
    start = horizontal,
    top = top,
    end = horizontal,
    bottom = 16.dp + LocalBottomBarInset.current,
)

/**
 * Pesan singkat di atas bottom bar melayang. Keyboard ditutup saat pesan muncul
 * (mis. setelah Simpan) supaya pesannya tidak tertutup.
 */
@Composable
fun BoxScope.RessistSnackbar(state: SnackbarHostState) {
    val keyboard = LocalSoftwareKeyboardController.current
    val visible = state.currentSnackbarData != null
    LaunchedEffect(visible) { if (visible) keyboard?.hide() }
    SnackbarHost(state, Modifier.align(Alignment.BottomCenter).padding(bottom = LocalBottomBarInset.current))
}

/** Latar gradien aplikasi (polos saat "Hitam pekat"). Dipasang sekali di akar. */
@Composable
fun RessistBackground(modifier: Modifier = Modifier, content: @Composable BoxScope.() -> Unit) {
    val colors = RessistTheme.colors
    val base = MaterialTheme.colorScheme.background
    Box(
        modifier.fillMaxSize().drawBehind {
            if (colors.flat) {
                drawRect(base)
                return@drawBehind
            }
            if (colors.isDark) {
                drawRect(Brush.linearGradient(colors.backdrop, Offset.Zero, Offset(size.width, size.height * 0.35f)))
                glow(colors.glow, Offset(0f, size.height * 0.26f), size.width, size.height * 0.34f)
                glow(colors.glow.copy(alpha = colors.glow.alpha * 0.6f), Offset(0f, size.height * 0.92f), size.width * 0.9f, size.height * 0.3f)
            } else {
                drawRect(Brush.verticalGradient(colors.backdrop))
                glow(colors.glow, Offset(size.width, size.height * 0.22f), size.width * 0.95f, size.height * 0.34f)
                glow(colors.backdrop.last(), Offset(0f, size.height * 0.62f), size.width * 0.8f, size.height * 0.32f)
            }
        },
        content = content,
    )
}

/** Cahaya elips yang memudar ke tepi. */
private fun DrawScope.glow(color: Color, center: Offset, radiusX: Float, radiusY: Float) {
    if (radiusX <= 0f || radiusY <= 0f) return
    scale(scaleX = 1f, scaleY = radiusY / radiusX, pivot = center) {
        drawCircle(Brush.radialGradient(listOf(color, color.copy(alpha = 0f)), center, radiusX), radiusX, center)
    }
}

/** Permukaan kaca: isi tembus pandang + tepi terang. */
@Composable
fun Modifier.glass(shape: Shape): Modifier {
    val colors = RessistTheme.colors
    return clip(shape)
        .background(Brush.linearGradient(listOf(colors.glassStart, colors.glassEnd)))
        .border(1.dp, colors.glassEdge, shape)
}

/* ---------- Header ---------- */

/** Tombol ikon bulat bergaya kaca (header). */
@Composable
fun RoundIconButton(
    @DrawableRes icon: Int,
    contentDescription: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    loading: Boolean = false,
    badge: Boolean = false,
) {
    Box(modifier.size(44.dp)) {
        Box(
            Modifier.matchParentSize().glass(CircleShape)
                .clickable(enabled = enabled && !loading, role = Role.Button, onClick = onClick),
            contentAlignment = Alignment.Center,
        ) {
            if (loading) {
                CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
            } else {
                Icon(painterResource(icon), contentDescription, Modifier.size(22.dp))
            }
        }
        if (badge) {
            Box(
                Modifier.align(Alignment.TopEnd).padding(3.dp).size(10.dp)
                    .background(MaterialTheme.colorScheme.primary, CircleShape),
            )
        }
    }
}

/**
 * Judul besar + aksi kanan di atas M3 TopAppBar transparan.
 * Inset status bar ditangani M3 secara otomatis.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun RessistHeader(
    title: String,
    modifier: Modifier = Modifier,
    navigateUp: (() -> Unit)? = null,
    actions: @Composable RowScope.() -> Unit = {},
) {
    TopAppBar(
        modifier = modifier,
        navigationIcon = {
            if (navigateUp != null) {
                RoundIconButton(
                    RessistIcons.ArrowBack,
                    contentDescription = "Kembali",
                    onClick = navigateUp,
                    modifier = Modifier.padding(start = 12.dp, end = 8.dp),
                )
            }
        },
        title = {
            Text(
                title,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                fontSize = 24.sp,
                fontWeight = FontWeight.Bold,
                letterSpacing = (-0.5).sp,
            )
        },
        actions = {
            Row(
                Modifier.padding(end = 12.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                content = actions,
            )
        },
        colors = TopAppBarDefaults.topAppBarColors(
            containerColor = Color.Transparent,
            scrolledContainerColor = Color.Transparent,
        ),
    )
}

/* ---------- Bottom bar melayang ---------- */

data class RessistTab(val label: String, @DrawableRes val icon: Int, @DrawableRes val activeIcon: Int)

@Composable
fun RessistBottomBar(
    tabs: List<RessistTab>,
    selected: Int,
    onSelect: (Int) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = RessistTheme.colors
    val shape = RoundedCornerShape(28.dp)
    Row(
        modifier = modifier.fillMaxWidth().navigationBarsPadding()
            .padding(start = 12.dp, end = 12.dp, bottom = 10.dp)
            .shadow(if (colors.flat) 0.dp else 10.dp, shape, ambientColor = NightInk, spotColor = NightInk.copy(alpha = 0.5f))
            .background(colors.navBar, shape)
            .border(1.dp, colors.glassEdge, shape)
            .padding(horizontal = 6.dp)
            .heightIn(min = 74.dp)
            .selectableGroup(),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        tabs.forEachIndexed { i, tab ->
            val active = i == selected
            val content = if (active) colors.onTint else MaterialTheme.colorScheme.onSurfaceVariant
            Column(
                modifier = Modifier.weight(1f).clip(RoundedCornerShape(22.dp))
                    .selectable(selected = active, role = Role.Tab) { onSelect(i) }
                    .padding(vertical = 6.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Box(
                    Modifier.size(38.dp).background(if (active) colors.tint else Color.Transparent, CircleShape),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        painterResource(if (active) tab.activeIcon else tab.icon),
                        contentDescription = null,
                        modifier = Modifier.size(24.dp),
                        tint = content,
                    )
                }
                Text(
                    tab.label,
                    fontSize = 11.sp,
                    fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    color = content,
                )
            }
        }
    }
}

/* ---------- Kartu & tombol ---------- */

private val CardShape = RoundedCornerShape(24.dp)
private val RowShape = RoundedCornerShape(20.dp)

/** Kartu kaca membulat, dipakai di semua layar. */
@Composable
fun RessistCard(modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    Box(modifier.fillMaxWidth().glass(CardShape).padding(16.dp)) { content() }
}

/** Kartu utama bergradien dengan siluet gunung. */
@Composable
fun HeroCard(
    modifier: Modifier = Modifier,
    onClick: (() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val colors = RessistTheme.colors
    CompositionLocalProvider(LocalContentColor provides colors.onHero) {
        Column(
            modifier.fillMaxWidth().clip(CardShape)
                .background(Brush.linearGradient(colors.hero))
                .drawBehind { hill(colors.heroHill.copy(alpha = 0.2f)) }
                .then(if (onClick != null) Modifier.clickable(role = Role.Button, onClick = onClick) else Modifier)
                .padding(16.dp),
            content = content,
        )
    }
}

private fun DrawScope.hill(color: Color) {
    val w = size.width * 0.55f
    val h = size.height * 0.72f
    val x = size.width - w
    val y = size.height - h
    val path = Path().apply {
        moveTo(x, size.height)
        for ((px, py) in listOf(0.33f to 0.49f, 0.44f to 0.63f, 0.69f to 0.12f, 0.85f to 0.41f, 1f to 0.29f)) {
            lineTo(x + w * px, y + h * py)
        }
        lineTo(size.width, size.height)
        close()
    }
    drawPath(path, color)
}

/** Lingkaran ikon putih di atas [HeroCard]. */
@Composable
fun HeroBadge(@DrawableRes icon: Int, size: Dp, iconSize: Dp, modifier: Modifier = Modifier) {
    val colors = RessistTheme.colors
    Box(modifier.size(size).background(colors.heroBadge, CircleShape), contentAlignment = Alignment.Center) {
        Icon(painterResource(icon), contentDescription = null, tint = colors.onHeroBadge, modifier = Modifier.size(iconSize))
    }
}

/** Tombol pill utama. */
@Composable
fun PrimaryPillButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    @DrawableRes icon: Int? = null,
) {
    Button(
        onClick = onClick,
        enabled = enabled,
        modifier = modifier.heightIn(min = 44.dp),
        shape = CircleShape,
        colors = ButtonDefaults.buttonColors(
            containerColor = MaterialTheme.colorScheme.primary,
            contentColor = MaterialTheme.colorScheme.onPrimary,
        ),
        contentPadding = PaddingValues(horizontal = 20.dp, vertical = 0.dp),
    ) {
        if (icon != null) {
            Icon(painterResource(icon), contentDescription = null, modifier = Modifier.size(18.dp))
            Spacer(Modifier.width(8.dp))
        }
        Text(text, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
    }
}

/** Tombol pill sekunder: isi tint lembut tanpa garis. */
@Composable
fun SecondaryPillButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    Button(
        onClick = onClick,
        enabled = enabled,
        modifier = modifier.heightIn(min = 44.dp),
        shape = CircleShape,
        colors = ButtonDefaults.buttonColors(
            containerColor = RessistTheme.colors.tint,
            contentColor = MaterialTheme.colorScheme.onSurface,
        ),
        contentPadding = PaddingValues(horizontal = 20.dp, vertical = 0.dp),
    ) {
        Text(text, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
    }
}

/** Kotak ikon tint membulat (menu & judul bagian). */
@Composable
fun IconBox(@DrawableRes icon: Int, contentDescription: String?, modifier: Modifier = Modifier) {
    val colors = RessistTheme.colors
    Box(
        modifier.size(38.dp).background(colors.tint, RoundedCornerShape(13.dp)),
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            painterResource(icon),
            contentDescription = contentDescription,
            tint = colors.onTint,
            modifier = Modifier.size(23.dp),
        )
    }
}

/** Pill nama mata kuliah. */
@Composable
fun CoursePill(text: String, modifier: Modifier = Modifier) {
    Surface(
        modifier = modifier,
        shape = CircleShape,
        color = RessistTheme.colors.tint,
    ) {
        Text(
            text,
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
            fontSize = 12.sp,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/** Pill status uppercase 10px (Terlewat merah). */
@Composable
fun StatusPill(text: String, container: Color, content: Color, modifier: Modifier = Modifier) {
    Surface(modifier = modifier, shape = CircleShape, color = container) {
        Text(
            text.uppercase(),
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
            fontSize = 10.sp,
            fontWeight = FontWeight.Bold,
            letterSpacing = 1.sp,
            color = content,
        )
    }
}

@Composable
fun EmptyState(message: String, modifier: Modifier = Modifier) {
    Box(
        modifier = modifier.fillMaxWidth().glass(RowShape).padding(24.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            message,
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

/* ---------- Baris tugas ringkas ---------- */

/**
 * Satu tugas per baris: centang · judul + deadline & mata kuliah · sisa waktu.
 * Tautan LMS ada di layar Detail Tugas.
 */
@Composable
fun TaskCardFrontend(
    task: Assignment,
    completing: Boolean,
    onComplete: () -> Unit,
    modifier: Modifier = Modifier,
    onClick: (() -> Unit)? = null,
) {
    val now = Clock.System.now()
    val overdue = !task.completed && task.deadline < now
    val scheme = MaterialTheme.colorScheme
    Row(
        modifier = modifier.fillMaxWidth().glass(RowShape)
            .then(if (onClick != null) Modifier.clickable(onClick = onClick) else Modifier)
            .heightIn(min = 60.dp)
            .padding(start = 6.dp, end = 14.dp, top = 6.dp, bottom = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        TaskCheck(task, completing, onComplete)
        Column(Modifier.weight(1f)) {
            Text(
                task.title,
                fontSize = 15.sp,
                lineHeight = 20.sp,
                fontWeight = FontWeight.Medium,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                textDecoration = if (task.completed) TextDecoration.LineThrough else null,
                color = if (task.completed) scheme.onSurfaceVariant else scheme.onSurface,
            )
            Text(
                listOfNotNull(task.deadline.formatShortId(), task.course).joinToString(" • "),
                fontSize = 12.5.sp,
                lineHeight = 17.sp,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                color = scheme.onSurfaceVariant,
            )
        }
        val left = if (task.completed) "" else shortRemaining(formatTimeRemainingId(task.deadline, now))
        if (left.isNotEmpty()) {
            Text(
                left,
                fontSize = 12.5.sp,
                lineHeight = 16.sp,
                fontWeight = FontWeight.SemiBold,
                textAlign = TextAlign.End,
                color = if (overdue) scheme.error else scheme.onSurfaceVariant,
                modifier = Modifier.padding(start = 6.dp),
            )
        }
    }
}

@Composable
private fun TaskCheck(task: Assignment, completing: Boolean, onComplete: () -> Unit) {
    val primary = MaterialTheme.colorScheme.primary
    Box(
        Modifier.size(44.dp).clip(CircleShape).then(
            if (task.completed || task.isReadOnly || completing) Modifier
            else Modifier.clickable(role = Role.Button, onClick = onComplete),
        ),
        contentAlignment = Alignment.Center,
    ) {
        when {
            task.completed -> Box(
                Modifier.size(25.dp).background(primary, CircleShape),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    painterResource(RessistIcons.Check),
                    contentDescription = "Selesai",
                    tint = MaterialTheme.colorScheme.onPrimary,
                    modifier = Modifier.size(17.dp),
                )
            }
            // Classroom read-only: ikon sumber, tanpa tombol selesai.
            task.isReadOnly -> Icon(
                painterResource(RessistIcons.DuoClassroom),
                contentDescription = "Google Classroom",
                tint = RessistTheme.colors.onTint,
                modifier = Modifier.size(24.dp),
            )
            completing -> CircularProgressIndicator(Modifier.size(24.dp), strokeWidth = 2.dp)
            else -> Box(
                Modifier.size(25.dp).border(2.dp, primary, CircleShape)
                    .semantics { contentDescription = "Tandai selesai: ${task.title}" },
            )
        }
    }
}

/* ---------- Statistik ---------- */

enum class StatTone { Late, Upcoming, Done, Total }

@Composable
private fun StatTone.color(): Color = with(RessistTheme.colors) {
    when (this@color) {
        StatTone.Late -> late
        StatTone.Upcoming -> upcoming
        StatTone.Done -> done
        StatTone.Total -> total
    }
}

@Composable
private fun StatBadge(@DrawableRes icon: Int, tone: StatTone) {
    val color = tone.color()
    Box(
        Modifier.size(42.dp)
            .background(color.copy(alpha = if (RessistTheme.colors.isDark) 0.2f else 0.15f), RoundedCornerShape(14.dp)),
        contentAlignment = Alignment.Center,
    ) {
        Icon(painterResource(icon), contentDescription = null, tint = color, modifier = Modifier.size(27.dp))
    }
}

/** Kartu statistik mendatar Ringkasan (grid 2x2): ikon kiri, angka + label kanan. */
@Composable
fun StatTile(label: String, value: Int, @DrawableRes icon: Int, tone: StatTone, modifier: Modifier = Modifier) {
    Row(
        modifier.glass(RowShape).padding(horizontal = 12.dp, vertical = 9.dp)
            .semantics(mergeDescendants = true) {},
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        StatBadge(icon, tone)
        Column {
            Text("$value", fontSize = 21.sp, lineHeight = 24.sp, fontWeight = FontWeight.Bold, letterSpacing = (-0.5).sp)
            Text(
                label,
                fontSize = 12.5.sp,
                lineHeight = 16.sp,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

/** Kartu statistik 2 kolom dengan keterangan dan progress bar opsional. */
@Composable
fun StatCardFrontend(
    label: String,
    value: Int,
    desc: String,
    @DrawableRes icon: Int,
    modifier: Modifier = Modifier,
    progress: Float? = null,
    tone: StatTone = StatTone.Total,
) {
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    Column(modifier.glass(CardShape).padding(16.dp)) {
        StatBadge(icon, tone)
        Spacer(Modifier.height(10.dp))
        Text("$value", fontSize = 25.sp, lineHeight = 30.sp, fontWeight = FontWeight.Bold, letterSpacing = (-0.5).sp)
        Text(label, fontSize = 13.sp, lineHeight = 18.sp, fontWeight = FontWeight.Medium)
        if (desc.isNotEmpty()) {
            Text(desc, fontSize = 12.sp, lineHeight = 16.sp, color = muted)
        }
        if (progress != null) {
            Spacer(Modifier.height(10.dp))
            ThinProgress(progress)
        }
    }
}

/** Progress bar tipis membulat. */
@Composable
fun ThinProgress(progress: Float, modifier: Modifier = Modifier) {
    LinearProgressIndicator(
        progress = { progress },
        modifier = modifier.fillMaxWidth().height(6.dp).clip(CircleShape),
        color = MaterialTheme.colorScheme.primary,
        trackColor = RessistTheme.colors.tint,
        gapSize = 0.dp,
        drawStopIndicator = {},
    )
}

/* ---------- Kalender bulanan ---------- */

data class CalItem(val id: String, val title: String, val date: LocalDate)

private fun Instant.toLocalDateOrNull(): LocalDate? = runCatching {
    if (this == Instant.DISTANT_FUTURE || this == Instant.DISTANT_PAST) return null
    val dt = toLocalDateTime(TimeZone.currentSystemDefault())
    LocalDate.of(dt.year, dt.month.number, dt.day)
}.getOrNull()

fun Assignment.toCalItem(): CalItem? {
    val date = deadline.toLocalDateOrNull() ?: return null
    return CalItem(id, title, date)
}

fun CalendarEvent.toCalItem(): CalItem? {
    val date = deadline.toLocalDateOrNull() ?: return null
    return CalItem(id, title, date)
}

/** Kalender bulanan: titik per hari menandai deadline (merah bila sudah lewat). */
@Composable
fun MonthCalendarGrid(
    items: List<CalItem>,
    modifier: Modifier = Modifier,
    month: YearMonth,
    onMonthChange: (YearMonth) -> Unit,
) {
    val today = LocalDate.now()
    val counts = remember(items) { items.groupingBy { it.date }.eachCount() }
    val scheme = MaterialTheme.colorScheme

    Column(modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(bottom = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                "${BULAN_PANJANG[month.monthValue]} ${month.year}",
                fontSize = 17.sp,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Text(
                "Hari ini",
                fontSize = 12.sp,
                color = scheme.onSurfaceVariant,
                modifier = Modifier.clip(CircleShape).background(RessistTheme.colors.tint)
                    .clickable { onMonthChange(YearMonth.now()) }
                    .padding(horizontal = 12.dp, vertical = 7.dp),
            )
            IconButton(onClick = { onMonthChange(month.minusMonths(1)) }, modifier = Modifier.size(40.dp)) {
                Icon(painterResource(RessistIcons.ChevronLeft), contentDescription = "Bulan lalu", modifier = Modifier.size(20.dp))
            }
            IconButton(onClick = { onMonthChange(month.plusMonths(1)) }, modifier = Modifier.size(40.dp)) {
                Icon(painterResource(RessistIcons.ChevronRight), contentDescription = "Bulan depan", modifier = Modifier.size(20.dp))
            }
        }
        Row(Modifier.fillMaxWidth()) {
            HARI_MINGGU_PERTAMA.forEach {
                Text(
                    it,
                    fontSize = 11.5.sp,
                    fontWeight = FontWeight.Medium,
                    textAlign = TextAlign.Center,
                    color = scheme.onSurfaceVariant,
                    modifier = Modifier.weight(1f).padding(vertical = 6.dp),
                )
            }
        }
        val offset = month.atDay(1).dayOfWeek.value % 7 // Minggu = 0
        val weeks = (offset + month.lengthOfMonth() + 6) / 7
        for (week in 0 until weeks) {
            Row(Modifier.fillMaxWidth()) {
                for (d in 0 until 7) {
                    val dayNum = week * 7 + d - offset + 1
                    val date = if (dayNum in 1..month.lengthOfMonth()) month.atDay(dayNum) else null
                    DayCell(date, today, date?.let { counts[it] } ?: 0, Modifier.weight(1f))
                }
            }
        }
    }
}

@Composable
private fun DayCell(date: LocalDate?, today: LocalDate, count: Int, modifier: Modifier) {
    val scheme = MaterialTheme.colorScheme
    Column(
        modifier.heightIn(min = 44.dp).semantics(mergeDescendants = true) {
            if (count > 0) stateDescription = "$count deadline"
        },
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        if (date == null) return@Column
        val isToday = date == today
        Box(
            Modifier.size(30.dp).background(if (isToday) scheme.primary else Color.Transparent, CircleShape),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                "${date.dayOfMonth}",
                fontSize = 13.sp,
                fontWeight = if (isToday) FontWeight.Bold else FontWeight.Normal,
                color = if (isToday) scheme.onPrimary else scheme.onSurface,
            )
        }
        if (count > 0) {
            val color = if (date < today) scheme.error else RessistTheme.colors.onTint
            Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                repeat(minOf(count, 3)) { Box(Modifier.size(6.dp).background(color, CircleShape)) }
            }
        }
    }
}
