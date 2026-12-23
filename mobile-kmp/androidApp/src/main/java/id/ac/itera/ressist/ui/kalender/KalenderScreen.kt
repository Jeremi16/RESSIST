package id.ac.itera.ressist.ui.kalender

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import id.ac.itera.ressist.ui.common.ErrorBox
import id.ac.itera.ressist.ui.common.LoadingBox
import id.ac.itera.ressist.ui.common.MonthCalendarGrid
import id.ac.itera.ressist.ui.common.RessistCard
import id.ac.itera.ressist.ui.common.RessistHeader
import id.ac.itera.ressist.ui.common.toCalItem
import org.koin.androidx.compose.koinViewModel
import id.ac.itera.ressist.ui.common.screenPadding
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.sp
import id.ac.itera.ressist.domain.model.CalendarEvent
import id.ac.itera.ressist.domain.time.formatTimeRemainingId
import id.ac.itera.ressist.ui.common.EmptyState
import id.ac.itera.ressist.ui.common.IconBox
import id.ac.itera.ressist.ui.common.RessistIcons
import id.ac.itera.ressist.ui.common.SectionTitle
import id.ac.itera.ressist.ui.common.formatShortId
import id.ac.itera.ressist.ui.common.glass
import id.ac.itera.ressist.ui.common.shortRemaining
import java.time.YearMonth
import kotlinx.datetime.Clock

/** Kalender bulanan + daftar deadline bulan yang dipilih (hanya pending yang tampil). */
@Composable
fun KalenderScreen(
    modifier: Modifier = Modifier,
    onBack: (() -> Unit)? = null,
    viewModel: KalenderViewModel = koinViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    var month by rememberSaveable { mutableStateOf(YearMonth.now()) }
    Column(modifier.fillMaxSize()) {
        RessistHeader(
            title = "Kalender",
            navigateUp = onBack,
        )
        when {
            state.isLoading -> LoadingBox(Modifier.fillMaxSize())
            state.error != null && state.events.isEmpty() ->
                ErrorBox(state.error!!, viewModel::load, Modifier.fillMaxSize())
            state.events.isEmpty() -> Column(Modifier.fillMaxSize().padding(24.dp)) {
                RessistCard {
                    Text("Belum ada event. Atur sumber LMS dulu di tab LMS.")
                }
            }
            else -> Column(
                modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(screenPadding()),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                if (state.fromCache) {
                    Text(
                        "Menampilkan data cache — tarik Tugas untuk sinkronkan",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                // Hanya pending (selesai disembunyikan) seperti web.
                val pending = remember(state.events) {
                    state.events.filter { !it.completed }.mapNotNull { e -> e.toCalItem()?.let { e to it } }
                }
                RessistCard {
                    MonthCalendarGrid(pending.map { it.second }, month = month, onMonthChange = { month = it })
                }
                SectionTitle("Deadline bulan ini")
                val inMonth = pending.filter { (_, item) -> YearMonth.from(item.date) == month }
                if (inMonth.isEmpty()) {
                    EmptyState("Tidak ada deadline di bulan ini")
                } else {
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        inMonth.forEach { (event, _) -> DeadlineRow(event) }
                    }
                }
            }
        }
    }
}

@Composable
private fun DeadlineRow(event: CalendarEvent) {
    val scheme = MaterialTheme.colorScheme
    val now = Clock.System.now()
    Row(
        Modifier.fillMaxWidth().glass(RoundedCornerShape(20.dp)).heightIn(min = 60.dp)
            .padding(horizontal = 14.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        IconBox(RessistIcons.DuoSchedule, contentDescription = null)
        Column(Modifier.weight(1f)) {
            Text(event.title, fontSize = 15.sp, lineHeight = 20.sp, fontWeight = FontWeight.Medium, maxLines = 2, overflow = TextOverflow.Ellipsis)
            Text(
                listOfNotNull(event.deadline.formatShortId(now), event.course).joinToString(" • "),
                fontSize = 12.5.sp,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                color = scheme.onSurfaceVariant,
            )
        }
        Text(
            shortRemaining(formatTimeRemainingId(event.deadline, now)),
            fontSize = 12.5.sp,
            lineHeight = 16.sp,
            fontWeight = FontWeight.SemiBold,
            textAlign = TextAlign.End,
            color = if (event.deadline < now) scheme.error else scheme.onSurfaceVariant,
        )
    }
}
