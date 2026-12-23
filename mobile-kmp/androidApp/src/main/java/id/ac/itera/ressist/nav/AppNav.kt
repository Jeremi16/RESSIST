package id.ac.itera.ressist.nav

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.material3.Scaffold
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import id.ac.itera.ressist.auth.AuthManager
import id.ac.itera.ressist.auth.RestoreResult
import id.ac.itera.ressist.reminders.NotificationHelper
import id.ac.itera.ressist.ui.common.LoadingBox
import id.ac.itera.ressist.ui.common.OfflineBanner
import id.ac.itera.ressist.ui.common.RessistBottomBar
import id.ac.itera.ressist.ui.common.RessistIcons
import id.ac.itera.ressist.ui.common.RessistTab
import id.ac.itera.ressist.ui.kalender.KalenderScreen
import id.ac.itera.ressist.ui.kelas.FilterKelasScreen
import id.ac.itera.ressist.ui.kelas.MataKuliahScreen
import id.ac.itera.ressist.ui.lainnya.LainnyaScreen
import id.ac.itera.ressist.ui.lainnya.TentangScreen
import id.ac.itera.ressist.ui.lms.LmsScreen
import id.ac.itera.ressist.ui.login.LoginScreen
import id.ac.itera.ressist.ui.overview.OverviewScreen
import id.ac.itera.ressist.ui.pengaturan.BatasTugasScreen
import id.ac.itera.ressist.ui.statistik.StatistikScreen
import id.ac.itera.ressist.ui.pengaturan.TampilanScreen
import id.ac.itera.ressist.ui.pengingat.PengingatScreen
import id.ac.itera.ressist.ui.profil.ProfilScreen
import id.ac.itera.ressist.ui.sinkronisasi.SinkronisasiScreen
import id.ac.itera.ressist.ui.tugas.TaskDetailScreen
import id.ac.itera.ressist.ui.tugas.TugasScreen
import id.ac.itera.ressist.ui.update.UpdateDialog
import id.ac.itera.ressist.ui.update.UpdateViewModel
import kotlinx.coroutines.flow.collectLatest
import org.koin.androidx.compose.koinViewModel
import org.koin.compose.koinInject
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.graphics.Color
import id.ac.itera.ressist.ui.common.LocalBottomBarInset

/** Bottom nav: 4 primer + Lainnya (Profil pindah ke Lainnya). */
private val TABS = listOf(
    RessistTab("Ringkasan", RessistIcons.Home, RessistIcons.DuoHome),
    RessistTab("Tugas", RessistIcons.Assignment, RessistIcons.DuoAssignment),
    RessistTab("LMS", RessistIcons.School, RessistIcons.DuoSchool),
    RessistTab("Pengingat", RessistIcons.Notifications, RessistIcons.DuoNotifications),
    RessistTab("Lainnya", RessistIcons.Widget, RessistIcons.DuoWidget),
)

/** Asks POST_NOTIFICATIONS once on Android 13+ (reminders are local). */
@Composable
private fun RequestNotificationPermission() {
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) return
    val context = LocalContext.current
    val launcher = rememberLauncherForActivityResult(
        ActivityResultContracts.RequestPermission(),
    ) { }
    LaunchedEffect(Unit) {
        if (ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) !=
            PackageManager.PERMISSION_GRANTED
        ) {
            launcher.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
    }
}

@Composable
fun AppNav(
    openTaskId: String? = null,
    onTaskOpened: () -> Unit = {},
    authManager: AuthManager = koinInject(),
) {
    val nav = rememberNavController()
    var start by rememberSaveable { mutableStateOf<String?>(null) }
    // Cold start: stored session + valid /v1/auth/me → straight to main.
    // Gagal sementara (offline/5xx) juga ke main: sesi belum tentu mati.
    LaunchedEffect(Unit) {
        start = if (
            authManager.hasStoredSession() &&
            authManager.restoreSession() != RestoreResult.Expired
        ) {
            Routes.MAIN
        } else {
            Routes.LOGIN
        }
    }
    LaunchedEffect(Unit) {
        authManager.signedOut.collectLatest {
            nav.navigate(Routes.LOGIN) {
                popUpTo(Routes.MAIN) { inclusive = true }
                launchSingleTop = true
            }
        }
    }
    val startRoute = start
    if (startRoute == null) {
        LoadingBox()
        return
    }
    NavHost(navController = nav, startDestination = startRoute) {
        composable(Routes.LOGIN) {
            LoginScreen(onLoggedIn = {
                nav.navigate(Routes.MAIN) {
                    popUpTo(Routes.LOGIN) { inclusive = true }
                    launchSingleTop = true
                }
            })
        }
        composable(Routes.MAIN) { MainScaffold(openTaskId = openTaskId, onTaskOpened = onTaskOpened) }
    }
}

@Composable
private fun MainScaffold(
    openTaskId: String?,
    onTaskOpened: () -> Unit,
    updateViewModel: UpdateViewModel = koinViewModel(),
) {
    var tab by rememberSaveable { mutableIntStateOf(0) }
    // Detail tugas (tab Ringkasan & Tugas), dibuka dari kartu atau tap notifikasi pengingat.
    var taskDetailId by rememberSaveable { mutableStateOf<String?>(null) }
    // Sub-navigasi internal:
    // - Kalender penuh & Statistik dibuka dari Ringkasan.
    // - Detail Tampilan/Kelas/Profil/Sinkronisasi/Tentang dibuka dari tab Lainnya.
    var showCalendar by rememberSaveable { mutableStateOf(false) }
    var showStats by rememberSaveable { mutableStateOf(false) }
    var lainnyaDetail by rememberSaveable { mutableStateOf<String?>(null) }
    // Riwayat tab untuk Back sistem: kembali ke menu sebelumnya, bukan keluar aplikasi.
    var tabHistory by rememberSaveable { mutableStateOf(listOf(0)) }
    fun selectTab(i: Int) {
        if (i == tab) return
        tab = i
        showCalendar = false
        showStats = false
        lainnyaDetail = null
        taskDetailId = null
        tabHistory = (tabHistory + i).takeLast(20)
    }
    LaunchedEffect(openTaskId) {
        val id = openTaskId ?: return@LaunchedEffect
        selectTab(1)
        taskDetailId = id
        onTaskOpened()
    }
    // Urutan: sub-halaman dulu (kalender/detail Lainnya), lalu riwayat tab.
    // BackHandler anak (mis. mode cari Tugas) diproses lebih dulu oleh Compose.
    BackHandler(enabled = taskDetailId != null || showCalendar || showStats || lainnyaDetail != null || tabHistory.size > 1) {
        when {
            taskDetailId != null -> taskDetailId = null
            showCalendar -> showCalendar = false
            showStats -> showStats = false
            lainnyaDetail != null -> lainnyaDetail = null
            tabHistory.size > 1 -> {
                tabHistory = tabHistory.dropLast(1)
                tab = tabHistory.last()
                showCalendar = false
                showStats = false
                taskDetailId = null
                lainnyaDetail = null
            }
        }
    }
    RequestNotificationPermission()
    // Auto-check pembaruan ala Mihon (tiap cold start, dibatasi 1x/24 jam
    // di UpdateViewModel). Popup saat aplikasi dibuka + notifikasi sistem
    // bila ada versi baru. "Nanti" menunda versi itu 24 jam (lihat ViewModel).
    val appContext = LocalContext.current
    val updateState by updateViewModel.state.collectAsStateWithLifecycle()
    LaunchedEffect(Unit) {
        val release = updateViewModel.autoCheck()
        if (release != null) {
            NotificationHelper.notifyUpdateAvailable(appContext, release.versionTag)
        }
    }
    Scaffold(
        containerColor = Color.Transparent, // latar gradien ada di akar (MainActivity)
        // Header (TopAppBar) sudah handle statusBars inset sendiri,
        // bottomBar sudah handle navigationBarsPadding sendiri.
        // Tanpa ini Scaffold kasih padding statusBar lagi → header turun 2x (gap hitam di screenshot).
        contentWindowInsets = WindowInsets(0.dp),
        bottomBar = {
            Column {
                OfflineBanner()
                RessistBottomBar(
                    tabs = TABS,
                    selected = tab,
                    onSelect = { selectTab(it) },
                )
            }
        },
    ) { padding ->
        // Isi layar menggulir di belakang bottom bar; jarak bawah lewat screenPadding().
        val modifier = Modifier
        CompositionLocalProvider(LocalBottomBarInset provides padding.calculateBottomPadding()) {
            when (tab) {
                0 -> when (val id = taskDetailId) {
                    null -> when {
                        showCalendar -> KalenderScreen(modifier, onBack = { showCalendar = false })
                        showStats -> StatistikScreen(onBack = { showStats = false }, modifier = modifier)
                        else -> OverviewScreen(
                            modifier,
                            onOpenCalendar = { showCalendar = true },
                            onOpenStats = { showStats = true },
                            onOpenTasks = { selectTab(1) },
                            onOpenTask = { taskDetailId = it.id },
                            onOpenReminders = { selectTab(3) },
                        )
                    }
                    else -> TaskDetailScreen(id, onBack = { taskDetailId = null }, modifier = modifier)
                }
                1 -> when (val id = taskDetailId) {
                    null -> TugasScreen(modifier, onOpenTask = { taskDetailId = it.id })
                    else -> TaskDetailScreen(id, onBack = { taskDetailId = null }, modifier = modifier)
                }
                2 -> LmsScreen(modifier)
                3 -> PengingatScreen(modifier = modifier)
                else -> when (lainnyaDetail) {
                    "tampilan" -> TampilanScreen(onBack = { lainnyaDetail = null }, modifier = modifier)
                    "batas" -> BatasTugasScreen(onBack = { lainnyaDetail = null }, modifier = modifier)
                    "statistik" -> StatistikScreen(onBack = { lainnyaDetail = null }, modifier = modifier)
                    "matkul" -> MataKuliahScreen(onBack = { lainnyaDetail = null }, modifier = modifier)
                    "filter" -> FilterKelasScreen(onBack = { lainnyaDetail = null }, modifier = modifier)
                    "profil" -> ProfilScreen(onBack = { lainnyaDetail = null }, modifier = modifier)
                    "sinkronisasi" -> SinkronisasiScreen(onBack = { lainnyaDetail = null }, modifier = modifier)
                    "tentang" -> TentangScreen(onBack = { lainnyaDetail = null }, modifier = modifier)
                    else -> LainnyaScreen(
                        onOpenMatkul = { lainnyaDetail = "matkul" },
                        onOpenFilter = { lainnyaDetail = "filter" },
                        onOpenProfil = { lainnyaDetail = "profil" },
                        onOpenTampilan = { lainnyaDetail = "tampilan" },
                        onOpenBatasTugas = { lainnyaDetail = "batas" },
                        onOpenStatistik = { lainnyaDetail = "statistik" },
                        onOpenSinkronisasi = { lainnyaDetail = "sinkronisasi" },
                        onOpenTentang = { lainnyaDetail = "tentang" },
                        modifier = modifier,
                    )
                }
            }
        }
    }
    // Popup versi baru saat aplikasi dibuka (satu-satunya dialog update global;
    // TentangScreen hanya memicu checkManual, tidak menampilkan dialog sendiri
    // agar tidak ganda — keduanya berbagi instance UpdateViewModel yang sama).
    updateState.release?.let { release ->
        UpdateDialog(
            release = release,
            downloading = updateState.downloading,
            progress = updateState.progress,
            downloadDone = updateState.downloadDone,
            onUpdate = { updateViewModel.startDownload(release) },
            onLater = { updateViewModel.skip(release) },
            onDismiss = updateViewModel::dismiss,
        )
    }
}
