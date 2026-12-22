package id.ac.itera.ressist

import id.ac.itera.ressist.data.SyncPrefs
import id.ac.itera.ressist.reminders.formatCountdown
import id.ac.itera.ressist.ui.kelas.parseSelectedClassCodes
import kotlinx.datetime.Instant
import kotlin.test.Test
import kotlin.test.assertEquals

class AppLogicTest {
    @Test
    fun countdown_labels() {
        val now = Instant.parse("2030-01-10T03:00:00Z") // 10.00 WIB
        for ((deadline, label) in listOf(
            "2030-01-10T03:59:00Z" to "kurang dari 1 jam lagi",
            "2030-01-10T02:00:00Z" to "kurang dari 1 jam lagi",
            "2030-01-10T09:00:00Z" to "6 jam lagi",
            "2030-01-11T03:00:00Z" to "besok",
            "2030-01-11T04:00:00Z" to "1 hari lagi",
            "2030-01-11T17:00:00Z" to "Hari ini", // 00.00 WIB, keputusan produk
            "2030-01-13T03:00:00Z" to "3 hari lagi",
        )) {
            assertEquals(label, formatCountdown(Instant.parse(deadline), now), deadline)
        }
    }

    @Test
    fun classCodes_acceptJsonAndLegacyForms() {
        for ((raw, codes) in listOf(
            null to emptyList(),
            " " to emptyList(),
            "[]" to emptyList(),
            "[\"RA\",\"RB\"]" to listOf("RA", "RB"),
            "ra" to listOf("RA"),
            "ra, rb,," to listOf("RA", "RB"),
        )) {
            assertEquals(codes, parseSelectedClassCodes(raw), raw)
        }
    }

    @Test
    fun syncInterval_isAtLeastAnHourOrManual() {
        for ((input, clean) in listOf(0 to 0, 1 to 60, -5 to 60, 60 to 60, 720 to 720)) {
            assertEquals(clean, SyncPrefs.sanitizeInterval(input))
        }
        assertEquals(
            listOf("Tiap 1 jam", "Tiap 3 jam", "Tiap 6 jam", "Tiap 12 jam", "Manual"),
            SyncPrefs.OPTIONS_MINUTES.map(SyncPrefs::labelFor),
        )
        assertEquals("Tiap 2 jam", SyncPrefs.labelFor(120))
    }
}
