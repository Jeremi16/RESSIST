package id.ac.itera.ressist.ui.lainnya

import androidx.compose.foundation.Image
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import id.ac.itera.ressist.ui.common.IconBox
import id.ac.itera.ressist.ui.common.RessistIcons
import id.ac.itera.ressist.ui.common.screenPadding
import androidx.compose.foundation.layout.Box
import id.ac.itera.ressist.ui.common.glass

private data class MenuItem(
    val icon: Int,
    val title: String,
    val subtitle: String,
    val onClick: () -> Unit,
)

/**
 * Tab "Lainnya" ala Mihon: tanpa header, logo di atas,
 * lalu menu pilihan (Kelas / Profil / Tampilan / Sinkronisasi / Tentang).
 */
@Composable
fun LainnyaScreen(
    onOpenMatkul: () -> Unit,
    onOpenFilter: () -> Unit,
    onOpenProfil: () -> Unit,
    onOpenStatistik: () -> Unit,
    onOpenTampilan: () -> Unit,
    onOpenBatasTugas: () -> Unit,
    onOpenSinkronisasi: () -> Unit,
    onOpenTentang: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(modifier.fillMaxSize()) {
        Column(
            modifier = Modifier.fillMaxSize().statusBarsPadding()
                .verticalScroll(rememberScrollState()).padding(screenPadding()),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Column(
                horizontalAlignment = Alignment.CenterHorizontally,
                modifier = Modifier.fillMaxWidth().padding(top = 8.dp, bottom = 8.dp),
            ) {
                Image(
                    painterResource(RessistIcons.LogoMark),
                    contentDescription = "Logo Ressist",
                    modifier = Modifier.size(80.dp),
                )
            }
            MenuGroup(
                title = "Kelola",
                items = listOf(
                    MenuItem(
                        RessistIcons.DuoPerson, "Profil",
                        "Akun saya", onOpenProfil,
                    ),
                    MenuItem(
                        RessistIcons.DuoChart, "Statistik",
                        "Progres & ketepatan waktu", onOpenStatistik,
                    ),
                    MenuItem(
                        RessistIcons.DuoBook, "Mata Kuliah",
                        "Alias & mute notifikasi", onOpenMatkul,
                    ),
                    MenuItem(
                        RessistIcons.DuoFunnel, "Filter Kelas",
                        "Filter tugas per kelas", onOpenFilter,
                    ),
                ),
            )
            MenuGroup(
                title = "Pengaturan",
                items = listOf(
                    MenuItem(
                        RessistIcons.DuoPalette, "Tampilan",
                        "Mode gelap/terang & ukuran teks", onOpenTampilan,
                    ),
                    MenuItem(
                        RessistIcons.DuoEyeOff, "Batas Tampilan Tugas",
                        "Sembunyikan deadline yang masih jauh", onOpenBatasTugas,
                    ),
                    MenuItem(
                        RessistIcons.DuoRefresh, "Sinkronisasi",
                        "Jadwal sync otomatis & status", onOpenSinkronisasi,
                    ),
                ),
            )
            MenuGroup(
                title = "Info",
                items = listOf(
                    MenuItem(
                        RessistIcons.DuoInfo, "Tentang",
                        "Versi aplikasi & info", onOpenTentang,
                    ),
                ),
            )
        }
    }
}

@Composable
private fun MenuGroup(title: String, items: List<MenuItem>) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(
            title,
            fontSize = 12.sp,
            fontWeight = FontWeight.Medium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(horizontal = 4.dp),
        )
        Box(Modifier.fillMaxWidth().glass(RoundedCornerShape(24.dp))) {
            Column {
                items.forEachIndexed { i, item ->
                    Row(
                        modifier = Modifier.fillMaxWidth()
                            .clickable { item.onClick() }
                            .padding(horizontal = 16.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(14.dp),
                    ) {
                        IconBox(item.icon, contentDescription = null)
                        Column(Modifier.weight(1f)) {
                            Text(item.title, fontSize = 15.sp, fontWeight = FontWeight.Medium)
                            Text(
                                item.subtitle,
                                fontSize = 12.sp,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                        Icon(
                            painterResource(RessistIcons.ChevronRight),
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                            tint = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    if (i < items.lastIndex) {
                        androidx.compose.material3.HorizontalDivider(
                            modifier = Modifier.padding(start = 68.dp),
                            color = MaterialTheme.colorScheme.outlineVariant,
                        )
                    }
                }
            }
        }
    }
}
