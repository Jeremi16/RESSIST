"use client";

import { Link } from "react-router-dom";
import { motion } from "framer-motion";
import {
  CalendarDays,
  Check,
  Download,
  Rocket,
  Tag,
} from "lucide-react";
import {
  DocsLayout,
} from "@/components/DocsLayout";
import { docsSidebar } from "@/components/docs-sidebar";

const APK_VERSION = "v0.4.7";
const APK_NAME = "ressist-0.4.7-code23-release.apk";
const APK_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${APK_VERSION}/${APK_NAME}`;
const APK_SIZE = "3.78 MB";
const APK_RELEASED = "4 November 2026";
const APK_MIN_ANDROID = "Android 8.0 atau lebih tinggi";

const V046_VERSION = "v0.4.6";
const V046_NAME = "ressist-0.4.6-code22-release.apk";
const V046_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V046_VERSION}/${V046_NAME}`;
const V046_SIZE = "3.78 MB";
const V046_RELEASED = "4 November 2026";

const V045_VERSION = "v0.4.5";
const V045_NAME = "ressist-0.4.5-code21-release.apk";
const V045_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V045_VERSION}/${V045_NAME}`;
const V045_SIZE = "3.78 MB";
const V045_RELEASED = "3 November 2026";

const V044_VERSION = "v0.4.4";
const V044_NAME = "ressist-0.4.4-code20-release.apk";
const V044_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V044_VERSION}/${V044_NAME}`;
const V044_SIZE = "3.16 MB";
const V044_RELEASED = "28 Oktober 2026";

const V043_VERSION = "v0.4.3";
const V043_NAME = "ressist-0.4.3-code19-release.apk";
const V043_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V043_VERSION}/${V043_NAME}`;
const V043_SIZE = "3.16 MB";
const V043_RELEASED = "28 Oktober 2026";

const V042_VERSION = "v0.4.2";
const V042_NAME = "ressist-0.4.2-code18-release.apk";
const V042_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V042_VERSION}/${V042_NAME}`;
const V042_SIZE = "3.13 MB";
const V042_RELEASED = "28 Oktober 2026";

const V041_VERSION = "v0.4.1";
const V041_NAME = "ressist-0.4.1-code17-release.apk";
const V041_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V041_VERSION}/${V041_NAME}`;
const V041_SIZE = "3.13 MB";
const V041_RELEASED = "4 Oktober 2026";

const V040_VERSION = "v0.4.0";
const V040_NAME = "ressist-0.4.0-code16-release.apk";
const V040_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V040_VERSION}/${V040_NAME}`;
const V040_SIZE = "3.45 MB";
const V040_RELEASED = "29 September 2026";

const V039_VERSION = "v0.3.9";
const V039_NAME = "ressist-0.3.9-code15-release.apk";
const V039_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V039_VERSION}/${V039_NAME}`;
const V039_SIZE = "3.45 MB";
const V039_RELEASED = "29 September 2026";

const V038_VERSION = "v0.3.8";
const V038_NAME = "ressist-0.3.8-code14-release.apk";
const V038_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V038_VERSION}/${V038_NAME}`;
const V038_SIZE = "3.45 MB";
const V038_RELEASED = "29 September 2026";

const V037_VERSION = "v0.3.7";
const V037_NAME = "ressist-0.3.7-code13-release.apk";
const V037_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V037_VERSION}/${V037_NAME}`;
const V037_SIZE = "3.45 MB";
const V037_RELEASED = "29 September 2026";

const V036_VERSION = "v0.3.6";
const V036_NAME = "ressist-0.3.6-code12-release.apk";
const V036_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V036_VERSION}/${V036_NAME}`;
const V036_SIZE = "3.44 MB";
const V036_RELEASED = "25 September 2026";

const V035_VERSION = "v0.3.5";
const V035_NAME = "ressist-0.3.5-code11-release.apk";
const V035_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V035_VERSION}/${V035_NAME}`;
const V035_SIZE = "3.44 MB";
const V035_RELEASED = "25 September 2026";

const V034_VERSION = "v0.3.4";
const V034_NAME = "ressist-0.3.4-code10-release.apk";
const V034_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V034_VERSION}/${V034_NAME}`;
const V034_SIZE = "3.44 MB";
const V034_RELEASED = "25 September 2026";

const V033_VERSION = "v0.3.3";
const V033_NAME = "ressist-0.3.3-code9-release.apk";
const V033_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V033_VERSION}/${V033_NAME}`;
const V033_SIZE = "3.44 MB";
const V033_RELEASED = "21 September 2026";

const V032_VERSION = "v0.3.2";
const V032_NAME = "ressist-0.3.2-code8-release.apk";
const V032_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V032_VERSION}/${V032_NAME}`;
const V032_SIZE = "3.44 MB";
const V032_RELEASED = "21 September 2026";

const V031_VERSION = "v0.3.1";
const V031_NAME = "ressist-0.3.1-code7-release.apk";
const V031_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V031_VERSION}/${V031_NAME}`;
const V031_SIZE = "3.44 MB";
const V031_RELEASED = "21 September 2026";

const V030_VERSION = "v0.3.0";
const V030_NAME = "ressist-0.3.0-code6-release.apk";
const V030_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V030_VERSION}/${V030_NAME}`;
const V030_SIZE = "3.44 MB";
const V030_RELEASED = "21 September 2026";

const V023_VERSION = "v0.2.3";
const V023_NAME = "ressist-0.2.3-code5-release.apk";
const V023_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V023_VERSION}/${V023_NAME}`;
const V023_SIZE = "3.42 MB";
const V023_RELEASED = "20 September 2026";

const V021_VERSION = "v0.2.1";
const V021_NAME = "ressist-0.2.1-code3-release.apk";
const V021_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V021_VERSION}/${V021_NAME}`;
const V021_SIZE = "3.41 MB";
const V021_RELEASED = "18 September 2026";

const V020_VERSION = "v0.2.0";
const V020_NAME = "ressist-0.2.0-code2-release.apk";
const V020_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V020_VERSION}/${V020_NAME}`;
const V020_SIZE = "3.41 MB";
const V020_RELEASED = "18 September 2026";

const V010_VERSION = "v0.1.0";
const V010_NAME = "ressist-0.1.0-code1-release.apk";
const V010_PATH = `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/${V010_VERSION}/${V010_NAME}`;
const V010_SIZE = "2.86 MB";
const V010_RELEASED = "18 September 2026";

type ReleaseEntry = {
  id: string;
  version: string;
  fileName: string;
  filePath: string;
  size: string;
  released: string;
  title: string;
  description: string;
  highlights: string[];
};

// Single source of truth — urutan terbaru dulu. Menambah rilis baru
// cukup tambah 1 objek di sini; sidebar + section ikut otomatis.
const RELEASES: ReleaseEntry[] = [
  {
    id: "v0-4-7",
    version: APK_VERSION,
    fileName: APK_NAME,
    filePath: APK_PATH,
    size: APK_SIZE,
    released: APK_RELEASED,
    title: "Statistik Progres Tugas",
    description: `Versi terbaru aplikasi Android (${APK_MIN_ANDROID}). Lihat progres tugasmu dari menu Lainnya → Statistik. Update langsung dari aplikasi atau timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Layar baru Lainnya → Statistik: jumlah dan persentase tugas yang selesai serta yang selesai tepat waktu.",
      "Jumlah tugas yang terlewat dan yang jatuh tempo dalam 7 hari ke depan.",
      "Rincian progres per mata kuliah, diurutkan dari yang paling banyak terlewat.",
      `Ringan — hanya sekitar ${APK_SIZE}.`,
    ],
  },
  {
    id: "v0-4-6",
    version: V046_VERSION,
    fileName: V046_NAME,
    filePath: V046_PATH,
    size: V046_SIZE,
    released: V046_RELEASED,
    title: "Tunda Pengingat 1 Jam",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Pengingat tugas kini bisa ditunda langsung dari notifikasinya. Update langsung dari aplikasi atau timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Tombol Ingatkan lagi 1 jam di notifikasi pengingat tugas.",
      "Saat pengingat muncul lagi, sisa waktu ke deadline dihitung ulang.",
      "Tugas yang sudah selesai tidak diingatkan lagi.",
      `Ringan — hanya sekitar ${V046_SIZE}.`,
    ],
  },
  {
    id: "v0-4-5",
    version: V045_VERSION,
    fileName: V045_NAME,
    filePath: V045_PATH,
    size: V045_SIZE,
    released: V045_RELEASED,
    title: "Widget Tugas Terdekat",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Tugas terdekat kini bisa dilihat dari home screen tanpa membuka aplikasi. Update langsung dari aplikasi atau timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Widget home screen berisi sampai 5 tugas dengan deadline terdekat, lengkap dengan mata kuliah dan sisa waktunya.",
      "Isi widget ikut diperbarui saat aplikasi sinkron di latar belakang.",
      "Ketuk widget untuk membuka aplikasi.",
      `Ringan — hanya sekitar ${V045_SIZE}.`,
    ],
  },
  {
    id: "v0-4-4",
    version: V044_VERSION,
    fileName: V044_NAME,
    filePath: V044_PATH,
    size: V044_SIZE,
    released: V044_RELEASED,
    title: "Info Server & Maintenance",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Aplikasi kini memberi tahu saat server bermasalah, dan UTS/UAS tidak lagi masuk daftar tugas. Update langsung dari aplikasi atau timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Layar khusus saat server tidak bisa dihubungi, sedang maintenance, atau HP tidak ada internet, dengan cek ulang otomatis tiap 30 detik.",
      "Tombol Pakai data offline untuk tetap membuka data yang tersimpan di HP.",
      "UTS dan UAS tidak lagi tampil di daftar tugas, pengingat, dan bot Telegram.",
      `Ringan — hanya sekitar ${V044_SIZE}.`,
    ],
  },
  {
    id: "v0-4-3",
    version: V043_VERSION,
    fileName: V043_NAME,
    filePath: V043_PATH,
    size: V043_SIZE,
    released: V043_RELEASED,
    title: "Detail Tugas dari Notifikasi",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Notifikasi pengingat kini bisa ditekan dan langsung membuka tugasnya. Update langsung dari aplikasi atau timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Halaman baru Detail Tugas: deadline, kelas, sumber, dan deskripsi tugas.",
      "Tekan notifikasi pengingat atau kartu di tab Tugas untuk membukanya.",
      "Tandai selesai atau buka tugas di LMS/Classroom langsung dari halaman detail.",
      `Ringan — hanya sekitar ${V043_SIZE}.`,
    ],
  },
  {
    id: "v0-4-2",
    version: V042_VERSION,
    fileName: V042_NAME,
    filePath: V042_PATH,
    size: V042_SIZE,
    released: V042_RELEASED,
    title: "Update Lebih Aman",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). File update kini diperiksa keasliannya sebelum dipasang. Update langsung dari aplikasi atau timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Ukuran dan SHA-256 file APK dicocokkan dengan data rilis; update dibatalkan kalau tidak cocok.",
      "Unduhan update yang masih berjalan dilanjutkan saat aplikasi dibuka ulang, tidak diulang dari awal.",
      "Tombol Nanti menunda popup versi yang sama selama 24 jam.",
      `Ringan — hanya sekitar ${V042_SIZE}.`,
    ],
  },
  {
    id: "v0-4-1",
    version: V041_VERSION,
    fileName: V041_NAME,
    filePath: V041_PATH,
    size: V041_SIZE,
    released: V041_RELEASED,
    title: "Popup Pembaruan Otomatis",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Setiap ada versi baru, aplikasi langsung menampilkan popup saat dibuka — tidak perlu cek manual ke Lainnya → Tentang. Update langsung dari aplikasi atau timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Popup versi baru muncul otomatis setiap aplikasi dibuka (maksimal 1x sehari, bisa pilih Nanti).",
      "Tombol Update Sekarang mengunduh dan memasang langsung dari dalam aplikasi.",
      "Logo aplikasi kini mengikuti file logo utama repo (lebih tajam, ukuran unduhan lebih kecil).",
      `Ringan — hanya sekitar ${V041_SIZE}.`,
    ],
  },
  {
    id: "v0-4-0",
    version: V040_VERSION,
    fileName: V040_NAME,
    filePath: V040_PATH,
    size: V040_SIZE,
    released: V040_RELEASED,
    title: "Tampilan Login Baru",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Halaman login tampil baru dengan kolase ikon dan tombol Google yang lebih besar. Update langsung dari aplikasi atau timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Halaman login didesain ulang: kolase ikon Ressist, judul besar, dan tombol pill hitam.",
      "Indikator loading kini tampil langsung di tombol Google saat proses masuk.",
      `Ringan — hanya sekitar ${V040_SIZE}.`,
    ],
  },
  {
    id: "v0-3-9",
    version: V039_VERSION,
    fileName: V039_NAME,
    filePath: V039_PATH,
    size: V039_SIZE,
    released: V039_RELEASED,
    title: "Perbaikan Logout",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Keluar dari akun kini langsung kembali ke halaman login. Update langsung dari aplikasi atau timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Tombol Keluar langsung membawa ke halaman login, tanpa harus menunggu atau memuat ulang.",
      "Ganti akun kini selalu menampilkan pemilih akun Google saat login berikutnya.",
      `Ringan — hanya sekitar ${V039_SIZE}.`,
    ],
  },
  {
    id: "v0-3-8",
    version: V038_VERSION,
    fileName: V038_NAME,
    filePath: V038_PATH,
    size: V038_SIZE,
    released: V038_RELEASED,
    title: "Perbaikan Login Google",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Memperbaiki login Google yang macet di dialog "Anda login kembali". Update langsung dari aplikasi atau timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Dialog \"Anda login kembali\" tidak lagi muncul berulang setelah menekan Lanjutkan.",
      "Sesi Google lama di HP otomatis dibersihkan sebelum login ulang.",
      `Ringan — hanya sekitar ${V038_SIZE}.`,
    ],
  },
  {
    id: "v0-3-7",
    version: V037_VERSION,
    fileName: V037_NAME,
    filePath: V037_PATH,
    size: V037_SIZE,
    released: V037_RELEASED,
    title: "Mode Offline",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Tugas, kelas, dan kalender tetap bisa dibuka tanpa internet. Update langsung dari aplikasi atau timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Tugas, kelas, dan kalender terakhir disimpan di HP dan tetap tampil saat tidak ada koneksi.",
      "Strip penanda muncul saat data yang tampil adalah data tersimpan, lengkap dengan waktu terakhir diperbarui.",
      "Data tersimpan otomatis dihapus saat logout.",
      `Ringan — hanya sekitar ${V037_SIZE}.`,
    ],
  },
  {
    id: "v0-3-6",
    version: V036_VERSION,
    fileName: V036_NAME,
    filePath: V036_PATH,
    size: V036_SIZE,
    released: V036_RELEASED,
    title: "Batas Tampilan Tugas",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Fokus ke tugas yang dekat: sembunyikan deadline yang masih jauh. Update langsung dari aplikasi atau timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Menu baru Lainnya → Batas Tampilan Tugas: tampilkan tugas 7, 14, 28, atau 60 hari ke depan saja.",
      "Berlaku di tab Tugas dan Beranda, lengkap dengan info jumlah tugas yang disembunyikan.",
      "Kalender dan pengingat tetap menampilkan semua tugas, jadi tidak ada deadline yang terlewat.",
      `Ringan — hanya sekitar ${V036_SIZE}.`,
    ],
  },
  {
    id: "v0-3-5",
    version: V035_VERSION,
    fileName: V035_NAME,
    filePath: V035_PATH,
    size: V035_SIZE,
    released: V035_RELEASED,
    title: "Update Langsung dari Aplikasi",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Memperbaiki fitur update di dalam aplikasi. Pengguna v0.3.4 atau lebih lama perlu memasang versi ini manual sekali dari halaman download.`,
    highlights: [
      "Tombol update di aplikasi kini memunculkan dialog pemasangan dengan benar.",
      "Jika pemasangan gagal, aplikasi menampilkan alasannya dan mencoba cara pemasangan lain.",
      "Unduhan update ulang tidak lagi bentrok dengan file unduhan sebelumnya.",
      `Ringan — hanya sekitar ${V035_SIZE}.`,
    ],
  },
  {
    id: "v0-3-4",
    version: V034_VERSION,
    fileName: V034_NAME,
    filePath: V034_PATH,
    size: V034_SIZE,
    released: V034_RELEASED,
    title: "Tetap Masuk Saat Offline",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Perbaikan sesi saat offline dan logout yang lebih bersih. Update langsung timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Buka aplikasi saat offline tidak lagi dilempar ke halaman login — langsung ke beranda, data dimuat ulang saat online.",
      "Logout selalu menghapus sesi di HP, walau sedang tanpa sinyal.",
      "Info versi di aplikasi kini selalu sesuai versi yang terpasang.",
      `Ringan — hanya sekitar ${V034_SIZE}.`,
    ],
  },
  {
    id: "v0-3-3",
    version: V033_VERSION,
    fileName: V033_NAME,
    filePath: V033_PATH,
    size: V033_SIZE,
    released: V033_RELEASED,
    title: "Sesi Anti-Logout",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Perbaikan sesi login di HP, web, dan backend sekaligus. Update langsung timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Sesi tidak lagi hilang saat sinyal tidak stabil atau server sibuk sesaat.",
      "Login tetap terjaga saat aplikasi sinkron di latar belakang.",
      "Web: halaman tidak lagi tiba-tiba kembali ke login setelah 3 hari pemakaian aktif.",
      `Ringan — hanya sekitar ${V033_SIZE}.`,
    ],
  },
  {
    id: "v0-3-2",
    version: V032_VERSION,
    fileName: V032_NAME,
    filePath: V032_PATH,
    size: V032_SIZE,
    released: V032_RELEASED,
    title: "Update Mulus & Install Lebih Tenang",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Update langsung timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Update via PackageInstaller session API: sistem mengenali sertifikat yang sama sebagai update resmi.",
      "Build debug dipisah (…ressist.dev, ala Mihon) agar tidak mencemari sertifikat rilis.",
      "Halaman download otomatis ikut rilis GitHub terbaru + panduan Play Protect.",
      `Ringan — hanya sekitar ${V032_SIZE}.`,
    ],
  },
  {
    id: "v0-3-1",
    version: V031_VERSION,
    fileName: V031_NAME,
    filePath: V031_PATH,
    size: V031_SIZE,
    released: V031_RELEASED,
    title: "Pengingat & Bot Telegram Lebih Andal",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Update langsung timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Penjadwalan pengingat lokal diperbaiki (termasuk util waktu + test).",
      "Format pesan dan handler bot Telegram diperbaiki + scheduler lebih stabil.",
      "Pratinjau event kalender di web diperbaiki.",
      `Ringan — hanya sekitar ${V031_SIZE}.`,
    ],
  },
  {
    id: "v0-3-0",
    version: V030_VERSION,
    fileName: V030_NAME,
    filePath: V030_PATH,
    size: V030_SIZE,
    released: V030_RELEASED,
    title: "Sinkronisasi Otomatis",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Update langsung timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Sinkronisasi otomatis berkala: tiap 1/3/6/12 jam atau manual, selalu force Moodle & Classroom.",
      "Layar baru Lainnya → Sinkronisasi: jadwal, mode WiFi-only, status, dan tombol sync manual.",
      "Notifikasi saat ada tugas baru + status Terakhir sync di Ringkasan.",
      "Pengaturan sync pindah dari tab Pengingat; tombol Manual kini full-width.",
      `Ringan — hanya sekitar ${V030_SIZE}.`,
    ],
  },
  {
    id: "v0-2-3",
    version: V023_VERSION,
    fileName: V023_NAME,
    filePath: V023_PATH,
    size: V023_SIZE,
    released: V023_RELEASED,
    title: "Cek Pembaruan Otomatis",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Update langsung timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Cek Pembaruan di Tentang: aplikasi tahu sendiri kalau ada versi baru.",
      "Notifikasi otomatis + unduh dan install langsung dari aplikasi.",
      "Tampilan Tentang baru: Versi, Cek Pembaruan, dan Yang Baru.",
      `Ringan — hanya sekitar ${V023_SIZE}.`,
    ],
  },
  {
    id: "v0-2-2",
    version: "v0.2.2",
    fileName: "ressist-0.2.2-code4-release.apk",
    filePath: `https://github.com/Jeremi16/RESSIST-MOBILE/releases/download/v0.2.2/ressist-0.2.2-code4-release.apk`,
    size: "3.41 MB",
    released: "19 September 2026",
    title: "Kelas Terpisah & Lainnya Rapi",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Update langsung timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Mata Kuliah dan Filter Kelas kini layar terpisah berheader sendiri, tanpa tab.",
      "Kartu beta dihapus; statistik tampil per layar sesuai konteks.",
      "Header Lainnya disederhanakan — logo saja, versi tetap ada di Tentang.",
      "Ringan — hanya sekitar 3.41 MB.",
    ],
  },
  {
    id: "v0-2-1",
    version: V021_VERSION,
    fileName: V021_NAME,
    filePath: V021_PATH,
    size: V021_SIZE,
    released: V021_RELEASED,
    title: "Kartu Bersih & Navigasi Rapi",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Update langsung timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Badge Classroom di kartu Tugas dihapus agar tampilan kartu bersih.",
      "Tombol Back HP kini kembali ke menu sebelumnya, tidak langsung keluar aplikasi.",
      `Ringan — hanya sekitar ${V021_SIZE}.`,
    ],
  },
  {
    id: "v0-2-0",
    version: V020_VERSION,
    fileName: V020_NAME,
    filePath: V020_PATH,
    size: V020_SIZE,
    released: V020_RELEASED,
    title: "Rebrand Biru & Pengingat Lokal",
    description: `Versi aplikasi Android (${APK_MIN_ANDROID}). Update langsung timpa versi lama, tidak perlu uninstall.`,
    highlights: [
      "Rebrand putih-biru dengan logo R Ressist di seluruh aplikasi.",
      "Tab Tugas ala Mihon: tab + badge angka + indikator animasi + tombol sinkron.",
      "Ringkasan: kartu statistik tonal, kartu Status Koneksi dihapus.",
      "Morning Briefing jam 07:00 WIB via notifikasi lokal Android.",
      "Tab Lainnya ala Mihon + halaman Tentang.",
      "Kelas dipecah jadi Mata Kuliah & Filter Kelas.",
      "Status Sistem: cek izin real-time + tombol ke Setelan.",
      `Ringan — hanya sekitar ${V020_SIZE}.`,
    ],
  },
  {
    id: "v0-1-0",
    version: V010_VERSION,
    fileName: V010_NAME,
    filePath: V010_PATH,
    size: V010_SIZE,
    released: V010_RELEASED,
    title: "Rilis Perdana Aplikasi Android",
    description: `Versi pertama aplikasi Android (${APK_MIN_ANDROID}). Semua yang kamu butuhkan untuk tidak ketinggalan deadline — dalam genggaman.`,
    highlights: [
      "Ringkasan tugas: Terlewat, Akan Datang, dan Selesai.",
      "Daftar tugas + tandai selesai langsung dari aplikasi.",
      "Kalender deadline agar tidak ketinggalan jadwal.",
      "Koneksi Moodle (kuliah2.itera.ac.id) & Google Classroom.",
      "Pengingat otomatis sebelum deadline langsung di HP.",
      `Ringan — hanya sekitar ${V010_SIZE}.`,
    ],
  },
];

const LATEST = RELEASES[0];

const SIDEBAR = docsSidebar(
  RELEASES.map((r) => ({ label: r.version, to: `#${r.id}` })),
);

function ReleaseSection({ entry }: { entry: ReleaseEntry }) {
  return (
    <motion.section
      id={entry.id}
      initial={{ opacity: 0, y: 8 }}
      animate={{ opacity: 1, y: 0 }}
      className="scroll-mt-24 relative pl-12 sm:pl-14"
    >
      <div className="absolute left-0 top-0 size-8 sm:size-9 rounded-none bg-[#0059D0] text-white flex items-center justify-center">
        <Rocket className="size-4" />
      </div>

      <div className="bg-white rounded-none border border-black/5 p-5 sm:p-6">
        <div className="flex flex-wrap items-start justify-between gap-3 mb-3">
          <div>
            <h3 className="font-display text-base sm:text-lg font-semibold text-black tracking-tight mb-1.5">
              {entry.title}
            </h3>
            <div className="flex flex-wrap items-center gap-3 text-sm text-black/40">
              <span className="flex items-center gap-1.5 font-medium text-black">
                <Tag className="size-3.5" />
                {entry.version}
              </span>
              <span className="flex items-center gap-1.5">
                <CalendarDays className="size-3.5" />
                {entry.released}
              </span>
            </div>
          </div>
          <a
            href={entry.filePath}
            download={entry.fileName}
            className="inline-flex items-center gap-2 h-10 px-5 rounded-none bg-[#0059D0] text-white text-sm font-medium hover:bg-[#0043A5] transition-colors"
          >
            <Download className="size-4" />
            Download ({entry.size})
          </a>
        </div>

        <p className="font-serif text-sm text-black/60 leading-relaxed mb-5">
          {entry.description}
        </p>

        <h4 className="text-xs font-medium tracking-wide text-black/40 mb-2.5">
          Yang Baru
        </h4>
        <ul className="grid gap-2 sm:grid-cols-2">
          {entry.highlights.map((item) => (
            <li
              key={item}
              className="flex items-start gap-2 text-sm text-black/70 bg-[#F5F5F5] px-3 py-2.5 rounded-none"
            >
              <Check className="size-4 text-black shrink-0 mt-0.5" />
              <span className="leading-snug">{item}</span>
            </li>
          ))}
        </ul>
      </div>
    </motion.section>
  );
}

export default function ChangeLog() {
  return (
    <DocsLayout
      versionLabel={LATEST.version}
      downloadHref={`/app#stabil`}
      sidebar={SIDEBAR}
    >
      <div className="space-y-8">
        <div>
          <h1 className="font-display text-3xl sm:text-4xl font-bold tracking-tight text-black mb-3">
            Changelog
          </h1>
          <p className="font-serif text-sm sm:text-base text-black/60 leading-relaxed">
            Ikuti perkembangan aplikasi Android Ressist dari rilis ke rilis.
          </p>
        </div>

        {/* Banner versi terbaru */}
        <motion.div
          initial={{ opacity: 0, y: 8 }}
          animate={{ opacity: 1, y: 0 }}
          className="bg-black rounded-none p-6 sm:p-8 text-white"
        >
          <div className="flex items-center gap-2 mb-3">
            <span className="px-2.5 py-1 rounded-full bg-white text-black text-xs font-medium">
              Latest
            </span>
            <span className="text-white/60 text-sm">{LATEST.version}</span>
          </div>
          <h2 className="font-display text-xl sm:text-2xl font-bold tracking-tight mb-2">
            {LATEST.title}
          </h2>
          <p className="font-serif text-white/60 text-sm leading-relaxed max-w-2xl">
            {LATEST.description}
          </p>
        </motion.div>

        {RELEASES.map((entry) => (
          <ReleaseSection key={entry.id} entry={entry} />
        ))}

        {/* Penutup */}
        <section className="bg-[#F5F5F5] rounded-none px-5 py-4">
          <p className="font-serif text-sm text-black/60 leading-relaxed">
            Belum install aplikasinya? Lihat{" "}
            <Link
              to="/app"
              className="text-black font-medium hover:underline"
            >
              halaman download
            </Link>{" "}
            untuk cara install dan file APK terbaru.
          </p>
        </section>
      </div>
    </DocsLayout>
  );
}
