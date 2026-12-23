package id.ac.itera.ressist

import id.ac.itera.ressist.data.SyncPrefs
import id.ac.itera.ressist.reminders.formatCountdown
import id.ac.itera.ressist.ui.common.formatShortId
import id.ac.itera.ressist.ui.common.greetingId
import id.ac.itera.ressist.ui.common.shortRemaining
import id.ac.itera.ressist.ui.kelas.parseSelectedClassCodes
import kotlinx.datetime.Instant
import kotlinx.datetime.TimeZone
import kotlin.test.Test
import kotlin.test.assertEquals

class AppLogicTest {
    @Test
    fun taskRow_labels() {
        for ((label, short) in listOf(
            "Tanpa deadline" to "",
            "Terlewat" to "Terlewat",
            "Terlewat 9 jam" to "Lewat\n9 jam",
            "Baru saja terlewat" to "Baru\nlewat",
            "3 hari lagi" to "3 hari",
            "Segera" to "Segera",
        )) {
            assertEquals(short, shortRemaining(label), label)
        }
        val now = Instant.parse("2026-12-23T03:00:00Z")
        val wib = TimeZone.of("Asia/Jakarta")
        for ((deadline, short) in listOf(
            Instant.parse("2026-12-24T16:59:00Z") to "24 Des, 23:59",
            Instant.parse("2026-12-31T17:05:00Z") to "1 Jan 2027, 00:05",
            Instant.DISTANT_FUTURE to "Tanpa deadline",
            Instant.DISTANT_PAST to "Tanpa deadline",
        )) {
            assertEquals(short, deadline.formatShortId(now, wib))
        }
    }

    @Test
    fun greeting_followsLocalHour() {
        for ((hour, text) in listOf(
            0 to "malam", 3 to "malam", 4 to "pagi", 10 to "pagi", 11 to "siang",
            14 to "siang", 15 to "sore", 17 to "sore", 18 to "malam", 23 to "malam",
        )) {
            assertEquals("Selamat $text", greetingId(hour), "jam $hour")
        }
    }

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
