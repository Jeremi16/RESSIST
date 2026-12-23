package id.ac.itera.ressist.ui.common

import androidx.annotation.DrawableRes
import id.ac.itera.ressist.R

/**
 * Ikon Solar (480 Design, CC BY 4.0 — kredit di layar Tentang) yang di-vendor
 * sebagai vector drawable. Nama polos = ikon garis untuk navigasi & tombol;
 * awalan `Duo` = duotone untuk isi kartu & tab aktif (lapisan kedua memakai
 * fillAlpha, jadi tetap mengikuti tint).
 * Dipakai via `Icon(painterResource(RessistIcons.Search), ...)`; warna
 * selalu dari tint call site agar ikut light/dark theme.
 */
object RessistIcons {
    @DrawableRes val Add = R.drawable.ic_add
    @DrawableRes val ArrowBack = R.drawable.ic_arrow_back
    @DrawableRes val Assignment = R.drawable.ic_assignment
    @DrawableRes val Check = R.drawable.ic_check
    @DrawableRes val ChevronLeft = R.drawable.ic_chevron_left
    @DrawableRes val ChevronRight = R.drawable.ic_chevron_right
    @DrawableRes val Close = R.drawable.ic_close
    @DrawableRes val Edit = R.drawable.ic_edit
    @DrawableRes val FilterList = R.drawable.ic_filter_list
    @DrawableRes val Home = R.drawable.ic_home
    @DrawableRes val Notifications = R.drawable.ic_notifications
    @DrawableRes val Refresh = R.drawable.ic_refresh
    @DrawableRes val Schedule = R.drawable.ic_schedule
    @DrawableRes val School = R.drawable.ic_school
    @DrawableRes val Search = R.drawable.ic_search
    @DrawableRes val Widget = R.drawable.ic_widget

    @DrawableRes val DuoAssignment = R.drawable.ic_duo_assignment
    @DrawableRes val DuoBook = R.drawable.ic_duo_book
    @DrawableRes val DuoCalendar = R.drawable.ic_duo_calendar
    @DrawableRes val DuoChart = R.drawable.ic_duo_chart
    @DrawableRes val DuoCheckCircle = R.drawable.ic_duo_check_circle
    @DrawableRes val DuoClassroom = R.drawable.ic_duo_classroom
    @DrawableRes val DuoDone = R.drawable.ic_duo_done
    @DrawableRes val DuoEyeOff = R.drawable.ic_duo_eye_off
    @DrawableRes val DuoFunnel = R.drawable.ic_duo_funnel
    @DrawableRes val DuoHome = R.drawable.ic_duo_home
    @DrawableRes val DuoHourglass = R.drawable.ic_duo_hourglass
    @DrawableRes val DuoInfo = R.drawable.ic_duo_info
    @DrawableRes val DuoLayers = R.drawable.ic_duo_layers
    @DrawableRes val DuoNotifications = R.drawable.ic_duo_notifications
    @DrawableRes val DuoPalette = R.drawable.ic_duo_palette
    @DrawableRes val DuoPerson = R.drawable.ic_duo_person
    @DrawableRes val DuoRefresh = R.drawable.ic_duo_refresh
    @DrawableRes val DuoSchedule = R.drawable.ic_duo_schedule
    @DrawableRes val DuoSchool = R.drawable.ic_duo_school
    @DrawableRes val DuoTrophy = R.drawable.ic_duo_trophy
    @DrawableRes val DuoWarning = R.drawable.ic_duo_warning
    @DrawableRes val DuoWidget = R.drawable.ic_duo_widget

    /** Monogram R Ressist (biru tua #0059D0 + aksen #60A8F8) — dipakai via Image, bukan Icon. */
    @DrawableRes val LogoMark = R.drawable.logo_mark

    /** Ilustrasi avatar Ringkasan (berwarna) — dipakai via Image. */
    @DrawableRes val AvatarLight = R.drawable.avatar_light
    @DrawableRes val AvatarDark = R.drawable.avatar_dark
}
