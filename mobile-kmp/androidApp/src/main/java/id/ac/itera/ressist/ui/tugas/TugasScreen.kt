package id.ac.itera.ressist.ui.tugas

import androidx.activity.compose.BackHandler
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
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import id.ac.itera.ressist.domain.model.Assignment
import androidx.compose.material3.RadioButton
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import id.ac.itera.ressist.ui.common.EmptyState
import id.ac.itera.ressist.ui.common.ErrorBox
import id.ac.itera.ressist.ui.common.LoadingBox
import id.ac.itera.ressist.ui.common.PrimaryPillButton
import id.ac.itera.ressist.ui.common.RessistHeader
import id.ac.itera.ressist.ui.common.RessistIcons
import id.ac.itera.ressist.ui.common.TaskCardFrontend
import org.koin.androidx.compose.koinViewModel
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import id.ac.itera.ressist.ui.common.RoundIconButton
import id.ac.itera.ressist.ui.common.glass
import id.ac.itera.ressist.ui.common.screenPadding
import id.ac.itera.ressist.ui.theme.RessistTheme
import id.ac.itera.ressist.ui.common.RessistSnackbar

/**
 * Tab Tugas: header judul + ikon sync/search/filter,
 * tab segmented Terlewat/Mendatang/Selesai + baris tugas ringkas.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TugasScreen(
    modifier: Modifier = Modifier,
    onOpenTask: (Assignment) -> Unit = {},
    viewModel: TugasViewModel = koinViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    val message = state.notice ?: state.error
    var searchOpen by remember { mutableStateOf(false) }
    var filterOpen by remember { mutableStateOf(false) }
    // true saat refresh dipicu tombol header (bukan tarik-untuk-refresh):
    // indikator pull disembunyikan agar hanya spinner header yang tampil.
    var headerSync by remember { mutableStateOf(false) }
    val pullState = rememberPullToRefreshState()
    val focusRequester = remember { FocusRequester() }
    val closeSearch = {
        searchOpen = false
        viewModel.setQuery("")
    }
    // Back sistem saat mode cari → tutup mode cari dulu.
    BackHandler(enabled = searchOpen) { closeSearch() }
    LaunchedEffect(Unit) { viewModel.refreshIfLoaded() }
    LaunchedEffect(searchOpen) {
        if (searchOpen) focusRequester.requestFocus()
    }
    LaunchedEffect(state.isRefreshing) {
        if (!state.isRefreshing) headerSync = false
    }
    LaunchedEffect(message) {
        message?.let {
            snackbar.showSnackbar(it)
            viewModel.consumeNotice()
        }
    }
    val filterActive = state.source != TugasSource.ALL || state.sort != TugasSort.DEADLINE_ASC
    Column(modifier.fillMaxSize()) {
        if (searchOpen) {
            // Mode cari MENGGANTIKAN header (pola contoh): ← + field + filter.
            SearchHeader(
                query = state.query,
                onQuery = viewModel::setQuery,
                onClose = closeSearch,
                onFilter = { filterOpen = true },
                filterActive = filterActive,
                focusRequester = focusRequester,
            )
        } else {
            RessistHeader(
                title = "Tugas",
                actions = {
                    RoundIconButton(
                        RessistIcons.Refresh,
                        "Sinkronkan tugas",
                        onClick = { headerSync = true; viewModel.refresh() },
                        enabled = !state.isRefreshing,
                        loading = state.isRefreshing && headerSync,
                    )
                    RoundIconButton(RessistIcons.Search, "Cari tugas", onClick = { searchOpen = true })
                    // Titik penanda saat filter/sort non-default aktif
                    RoundIconButton(
                        RessistIcons.FilterList,
                        if (filterActive) "Filter aktif" else "Filter & urutan",
                        onClick = { filterOpen = true },
                        badge = filterActive,
                    )
                },
            )
        }
        when {
            state.isLoading -> LoadingBox(Modifier.fillMaxSize())
            state.buckets == null -> ErrorBox(state.error ?: "Gagal memuat", viewModel::load, Modifier.fillMaxSize())
            else -> {
                if (filterActive) {
                    Row(
                        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        if (state.source != TugasSource.ALL) {
                            FilterChip(
                                selected = true,
                                onClick = { viewModel.setSource(TugasSource.ALL) },
                                label = { Text(state.source.label) },
                                trailingIcon = { Icon(painterResource(RessistIcons.Close), contentDescription = null, modifier = Modifier.size(14.dp)) },
                            )
                        }
                        if (state.sort != TugasSort.DEADLINE_ASC) {
                            FilterChip(
                                selected = true,
                                onClick = { viewModel.setSort(TugasSort.DEADLINE_ASC) },
                                label = { Text(state.sort.label) },
                                trailingIcon = { Icon(painterResource(RessistIcons.Close), contentDescription = null, modifier = Modifier.size(14.dp)) },
                            )
                        }
                        Text(
                            "Hapus",
                            fontSize = 12.sp,
                            fontWeight = FontWeight.Medium,
                            color = RessistTheme.colors.onTint,
                            modifier = Modifier.clickable { viewModel.clearFilter() }.padding(8.dp),
                        )
                    }
                }
                if (state.selectedTab == 1 && state.hiddenCount > 0) {
                    Text(
                        "${state.hiddenCount} tugas disembunyikan (deadline > ${state.horizonDays} hari)",
                        fontSize = 12.sp,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(horizontal = 20.dp, vertical = 4.dp),
                    )
                }
                TaskTabs(
                    counts = listOf(
                        state.buckets!!.overdue.size,
                        state.buckets!!.upcoming.size,
                        state.buckets!!.done.size,
                    ),
                    selected = state.selectedTab,
                    onSelect = viewModel::selectTab,
                )
                PullToRefreshBox(
                    isRefreshing = state.isRefreshing,
                    onRefresh = viewModel::refresh,
                    modifier = Modifier.fillMaxSize(),
                    state = pullState,
                    indicator = {
                        // Sync via tombol header: cukup spinner header, tanpa indikator tengah.
                        if (!headerSync) {
                            PullToRefreshDefaults.Indicator(
                                modifier = Modifier.align(Alignment.TopCenter),
                                isRefreshing = state.isRefreshing,
                                state = pullState,
                            )
                        }
                    },
                ) {
                    val list = viewModel.visibleTasks()
                    if (list.isEmpty()) {
                        Column(Modifier.fillMaxSize().padding(16.dp)) {
                            EmptyState(
                                if (state.isFiltering) "Tidak cocok dengan pencarian/filter"
                                else "Tidak ada tugas di sini",
                            )
                            Text(
                                "Tarik ke bawah untuk sinkronkan",
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.align(Alignment.CenterHorizontally).padding(top = 12.dp),
                            )
                        }
                    } else {
                        LazyColumn(
                            modifier = Modifier.fillMaxSize(),
                            contentPadding = screenPadding(top = 12.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            items(list, key = { it.id }) { task ->
                                TaskCardFrontend(
                                    task = task,
                                    completing = state.completingId == task.id,
                                    onComplete = { viewModel.complete(task) },
                                    onClick = { onOpenTask(task) },
                                )
                            }
                        }
                    }
                    RessistSnackbar(snackbar)
                }
                if (filterOpen) {
                    FilterSheet(
                        sort = state.sort,
                        source = state.source,
                        onSort = viewModel::setSort,
                        onSource = viewModel::setSource,
                        onReset = viewModel::clearFilter,
                        onClose = { filterOpen = false },
                    )
                }
            }
        }
    }
}

/**
 * Header mode cari: menggantikan judul dengan ← + field "Cari..." + filter.
 * Tinggi/padding disamakan dengan [RessistHeader] agar tidak lompat layout.
 */
@Composable
private fun SearchHeader(
    query: String,
    onQuery: (String) -> Unit,
    onClose: () -> Unit,
    onFilter: () -> Unit,
    filterActive: Boolean,
    focusRequester: FocusRequester,
) {
    val keyboard = LocalSoftwareKeyboardController.current
    Row(
        modifier = Modifier.fillMaxWidth().statusBarsPadding().height(64.dp).padding(horizontal = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        RoundIconButton(RessistIcons.ArrowBack, "Tutup pencarian", onClose)
        Row(
            Modifier.weight(1f).height(44.dp).glass(CircleShape).padding(start = 16.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            BasicTextField(
                value = query,
                onValueChange = onQuery,
                singleLine = true,
                textStyle = MaterialTheme.typography.bodyLarge.copy(color = MaterialTheme.colorScheme.onBackground),
                cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                keyboardActions = KeyboardActions(onSearch = { keyboard?.hide() }),
                modifier = Modifier.weight(1f).focusRequester(focusRequester),
                decorationBox = { inner ->
                    Box(contentAlignment = Alignment.CenterStart) {
                        if (query.isEmpty()) {
                            Text(
                                "Cari...",
                                style = MaterialTheme.typography.bodyLarge,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                        inner()
                    }
                },
            )
            if (query.isNotEmpty()) {
                IconButton(onClick = { onQuery("") }) {
                    Icon(painterResource(RessistIcons.Close), contentDescription = "Hapus", modifier = Modifier.size(20.dp))
                }
            }
        }
        RoundIconButton(
            RessistIcons.FilterList,
            if (filterActive) "Filter aktif" else "Filter & urutan",
            onFilter,
            badge = filterActive,
        )
    }
}

/** Tab segmented: pill aktif berwarna primer + jumlah tugas (sembunyi saat 0). */
@Composable
private fun TaskTabs(counts: List<Int>, selected: Int, onSelect: (Int) -> Unit) {
    val scheme = MaterialTheme.colorScheme
    Row(
        Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp)
            .glass(CircleShape).padding(4.dp).selectableGroup(),
    ) {
        listOf("Terlewat", "Mendatang", "Selesai").forEachIndexed { i, title ->
            val active = selected == i
            val content = if (active) scheme.onPrimary else scheme.onSurfaceVariant
            Row(
                modifier = Modifier.weight(if (i == 1) 1.2f else 1f).clip(CircleShape) // "Mendatang" paling panjang
                    .background(if (active) scheme.primary else Color.Transparent)
                    .selectable(selected = active, role = Role.Tab) { onSelect(i) }
                    .heightIn(min = 40.dp).padding(horizontal = 4.dp),
                horizontalArrangement = Arrangement.spacedBy(4.dp, Alignment.CenterHorizontally),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    title,
                    fontSize = 13.sp,
                    letterSpacing = 0.sp,
                    fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    color = content,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (counts[i] > 0) {
                    Text(
                        "${counts[i]}",
                        fontSize = 11.sp,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        color = content,
                        modifier = Modifier
                            .background(if (active) content.copy(alpha = 0.22f) else RessistTheme.colors.tint, CircleShape)
                            .padding(horizontal = 6.dp, vertical = 1.dp),
                    )
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun FilterSheet(
    sort: TugasSort,
    source: TugasSource,
    onSort: (TugasSort) -> Unit,
    onSource: (TugasSource) -> Unit,
    onReset: () -> Unit,
    onClose: () -> Unit,
) {
    ModalBottomSheet(onDismissRequest = onClose, sheetState = rememberModalBottomSheetState()) {
        Column(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 20.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("Filter & Urutan", fontSize = 16.sp, fontWeight = FontWeight.SemiBold)
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Icon(painterResource(RessistIcons.Refresh), contentDescription = null, modifier = Modifier.size(14.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(
                        "Atur ulang",
                        fontSize = 12.sp,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.clickable { onReset() }.padding(8.dp),
                    )
                }
            }
            Column {
                Text("Sumber", fontSize = 12.sp, fontWeight = FontWeight.Medium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(top = 8.dp)) {
                    TugasSource.entries.forEach {
                        FilterChip(
                            selected = source == it,
                            onClick = { onSource(it) },
                            label = { Text(it.label) },
                        )
                    }
                }
            }
            Column {
                Text("Urutan", fontSize = 12.sp, fontWeight = FontWeight.Medium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                TugasSort.entries.forEach {
                    Row(
                        modifier = Modifier.fillMaxWidth().clickable { onSort(it) }.padding(vertical = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        RadioButton(selected = sort == it, onClick = { onSort(it) })
                        Text(it.label, fontSize = 14.sp, modifier = Modifier.padding(start = 8.dp))
                    }
                }
            }
            PrimaryPillButton("Terapkan", onClose, modifier = Modifier.align(Alignment.End))
            Spacer(Modifier.height(24.dp))
        }
    }
}
