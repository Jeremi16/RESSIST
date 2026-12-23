package id.ac.itera.ressist.ui.overview

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import id.ac.itera.ressist.domain.model.Assignment
import id.ac.itera.ressist.domain.model.TaskBuckets
import id.ac.itera.ressist.domain.time.formatLastSyncId
import id.ac.itera.ressist.ui.common.EmptyState
import id.ac.itera.ressist.ui.common.ErrorBox
import id.ac.itera.ressist.ui.common.HeroBadge
import id.ac.itera.ressist.ui.common.HeroCard
import id.ac.itera.ressist.ui.common.LoadingBox
import id.ac.itera.ressist.ui.common.MonthCalendarGrid
import id.ac.itera.ressist.ui.common.PrimaryPillButton
import id.ac.itera.ressist.ui.common.RessistCard
import id.ac.itera.ressist.ui.common.RessistIcons
import id.ac.itera.ressist.ui.common.RoundIconButton
import id.ac.itera.ressist.ui.common.StatTile
import id.ac.itera.ressist.ui.common.StatTone
import id.ac.itera.ressist.ui.common.TaskCardFrontend
import id.ac.itera.ressist.ui.common.greetingId
import id.ac.itera.ressist.ui.common.screenPadding
import id.ac.itera.ressist.ui.common.toCalItem
import id.ac.itera.ressist.ui.theme.RessistTheme
import org.koin.androidx.compose.koinViewModel
import java.time.LocalTime
import java.time.YearMonth
import kotlin.math.roundToInt

/** Ringkasan: sapaan, statistik 2x2, progres, tugas terdekat, kalender. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun OverviewScreen(
    modifier: Modifier = Modifier,
    onOpenCalendar: () -> Unit = {},
    onOpenStats: () -> Unit = {},
    onOpenTasks: () -> Unit = {},
    onOpenTask: (Assignment) -> Unit = {},
    onOpenReminders: () -> Unit = {},
    viewModel: OverviewViewModel = koinViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    var month by rememberSaveable { mutableStateOf(YearMonth.now()) }
    LaunchedEffect(Unit) { viewModel.refreshIfLoaded() }
    val buckets = state.buckets
    Box(modifier.fillMaxSize().statusBarsPadding()) {
        when {
            state.isLoading -> LoadingBox()
            buckets == null -> ErrorBox(state.error ?: "Gagal memuat", viewModel::load)
            else -> PullToRefreshBox(
                isRefreshing = state.isSyncing,
                onRefresh = viewModel::sync,
                modifier = Modifier.fillMaxSize(),
            ) {
                Column(
                    modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState())
                        .padding(screenPadding(horizontal = 18.dp)),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    val name = (state.account?.name ?: state.user?.name).orEmpty()
                        .trim().substringBefore(' ').ifEmpty { "Mahasiswa" }
                    // Jarak negatif: avatar terselip di balik kartu statistik.
                    Column(verticalArrangement = Arrangement.spacedBy((-12).dp)) {
                        Greeting(name, buckets, state.isSyncing, viewModel::sync, onOpenReminders)
                        StatsGrid(buckets)
                    }
                    state.error?.let {
                        Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
                    }
                    if (state.stale) {
                        StaleCard(onSync = viewModel::sync, syncing = state.isSyncing)
                    }
                    ProgressCard(buckets, onOpenStats)

                    SectionHeader("Tugas terdekat", "Lihat semua", onOpenTasks)
                    val nearest = buckets.upcoming.take(3)
                    if (nearest.isEmpty()) {
                        EmptyState("Belum ada deadline mendatang")
                    } else {
                        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            nearest.forEach { task ->
                                TaskCardFrontend(
                                    task = task,
                                    completing = state.completingId == task.id,
                                    onComplete = { viewModel.complete(task) },
                                    onClick = { onOpenTask(task) },
                                )
                            }
                        }
                    }

                    SectionHeader("Kalender", "Lihat penuh", onOpenCalendar)
                    RessistCard {
                        // Hanya tugas yang belum selesai, seperti di web.
                        MonthCalendarGrid(
                            items = (buckets.overdue + buckets.upcoming).mapNotNull { it.toCalItem() },
                            month = month,
                            onMonthChange = { month = it },
                        )
                    }
                    Text(
                        "Terakhir sync otomatis: ${formatLastSyncId(state.lastSuccess)}",
                        fontSize = 12.sp,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.align(Alignment.CenterHorizontally),
                    )
                }
            }
        }
    }
}

@Composable
private fun Greeting(
    name: String,
    buckets: TaskBuckets,
    syncing: Boolean,
    onSync: () -> Unit,
    onOpenReminders: () -> Unit,
) {
    val colors = RessistTheme.colors
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    Box(Modifier.fillMaxWidth().heightIn(min = 158.dp)) {
        Column(
            Modifier.align(Alignment.CenterStart).padding(end = 116.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(greetingId(LocalTime.now().hour), fontSize = 14.sp, color = muted)
            Text(
                "Halo, $name",
                fontSize = 28.sp,
                lineHeight = 34.sp,
                fontWeight = FontWeight.Bold,
                letterSpacing = (-0.6).sp,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                "Ada ${buckets.upcoming.size} tugas mendatang, " +
                    if (buckets.overdue.isEmpty()) "semua masih aman." else "${buckets.overdue.size} sudah terlewat.",
                fontSize = 14.sp,
                lineHeight = 20.sp,
                color = muted,
            )
        }
        Row(Modifier.align(Alignment.TopEnd), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            RoundIconButton(RessistIcons.Refresh, "Sinkronkan", onSync, loading = syncing)
            RoundIconButton(RessistIcons.Notifications, "Pengingat", onOpenReminders)
        }
        Image(
            painterResource(if (colors.isDark) RessistIcons.AvatarDark else RessistIcons.AvatarLight),
            contentDescription = null,
            modifier = Modifier.align(Alignment.BottomEnd).size(108.dp).clip(CircleShape)
                .background(Brush.linearGradient(colors.avatar)),
        )
    }
}

/** Grid statistik 2 kolom x 2 baris. */
@Composable
private fun StatsGrid(buckets: TaskBuckets) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            StatTile("Terlewat", buckets.overdue.size, RessistIcons.DuoWarning, StatTone.Late, Modifier.weight(1f))
            StatTile("Mendatang", buckets.upcoming.size, RessistIcons.DuoHourglass, StatTone.Upcoming, Modifier.weight(1f))
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            StatTile("Selesai", buckets.done.size, RessistIcons.DuoDone, StatTone.Done, Modifier.weight(1f))
            StatTile("Total", buckets.total, RessistIcons.DuoLayers, StatTone.Total, Modifier.weight(1f))
        }
    }
}

/** Kartu progres besar; membuka layar Statistik. */
@Composable
private fun ProgressCard(buckets: TaskBuckets, onClick: () -> Unit) {
    val colors = RessistTheme.colors
    val rate = if (buckets.total > 0) buckets.done.size.toFloat() / buckets.total else 0f
    val allDone = buckets.total > 0 && buckets.done.size == buckets.total
    HeroCard(onClick = onClick) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            HeroBadge(RessistIcons.DuoTrophy, size = 34.dp, iconSize = 22.dp)
            Text("Progres tugas", fontSize = 14.sp, fontWeight = FontWeight.Medium)
        }
        Spacer(Modifier.height(12.dp))
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Column(Modifier.weight(1f)) {
                Text(
                    if (allDone) "Semua beres" else "Tetap semangat",
                    fontSize = 22.sp,
                    lineHeight = 28.sp,
                    fontWeight = FontWeight.Bold,
                    letterSpacing = (-0.4).sp,
                )
                Text(
                    if (buckets.total == 0) "Belum ada tugas"
                    else "${buckets.done.size} dari ${buckets.total} tugas selesai",
                    fontSize = 13.sp,
                )
            }
            HeroBadge(RessistIcons.ChevronRight, size = 40.dp, iconSize = 20.dp)
        }
        Spacer(Modifier.height(14.dp))
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            LinearProgressIndicator(
                progress = { rate },
                modifier = Modifier.weight(1f).height(12.dp).clip(CircleShape),
                color = colors.onHero,
                trackColor = colors.onHero.copy(alpha = 0.28f),
                gapSize = 0.dp,
                drawStopIndicator = {},
            )
            Text("${(rate * 100).roundToInt()}%", fontSize = 15.sp, fontWeight = FontWeight.Bold)
        }
    }
}

@Composable
private fun SectionHeader(title: String, action: String, onAction: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().padding(top = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Text(title, fontSize = 18.sp, fontWeight = FontWeight.Bold, letterSpacing = (-0.3).sp)
        Row(
            Modifier.clip(CircleShape).clickable(role = Role.Button, onClick = onAction)
                .heightIn(min = 40.dp).padding(start = 12.dp, end = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            val color = RessistTheme.colors.onTint
            Text(action, fontSize = 13.sp, fontWeight = FontWeight.Medium, color = color)
            Icon(painterResource(RessistIcons.ChevronRight), contentDescription = null, Modifier.size(16.dp), tint = color)
        }
    }
}

@Composable
private fun StaleCard(onSync: () -> Unit, syncing: Boolean) {
    RessistCard {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Icon(painterResource(RessistIcons.DuoWarning), contentDescription = null, tint = MaterialTheme.colorScheme.error)
                Text("Data lebih dari 6 jam", fontWeight = FontWeight.Bold, fontSize = 14.sp)
            }
            Text(
                "Sinkronkan ulang agar pengingat akurat.",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            PrimaryPillButton(
                if (syncing) "Menyinkronkan…" else "Sinkronkan",
                onSync,
                enabled = !syncing,
                icon = RessistIcons.Refresh,
            )
        }
    }
}
