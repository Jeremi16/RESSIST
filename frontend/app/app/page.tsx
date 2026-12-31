"use client";

import { useState } from "react";
import { Link } from "react-router-dom";
import { motion } from "framer-motion";
import {
  ArrowRight,
  Bell,
  CalendarDays,
  Check,
  Copy,
  Download,
  Globe,
  Smartphone,
  Tag,
  TriangleAlert,
  Zap,
} from "lucide-react";
import { DocsLayout } from "@/components/DocsLayout";
import { docsSidebar } from "@/components/docs-sidebar";
import { formatDate, formatSize, useLatestRelease } from "@/lib/latest-release";

const APK_MIN_ANDROID = "Android 8.0 atau lebih tinggi";

const SIDEBAR = docsSidebar([
  { label: "Rilis Stabil", to: "#stabil" },
  { label: "Detail File", to: "#detail" },
  { label: "Cara Install", to: "#install" },
  { label: "FAQ", to: "#faq" },
]);

const CHANGELOG = [
  "Layar baru Lainnya → Statistik: jumlah dan persentase tugas yang selesai serta yang selesai tepat waktu.",
  "Jumlah tugas yang terlewat dan yang jatuh tempo dalam 7 hari ke depan.",
  "Rincian progres per mata kuliah, diurutkan dari yang paling banyak terlewat.",
];

const INSTALL_STEPS = [
  {
    step: "1",
    title: "Download file APK",
    description:
      "Ketuk tombol download di halaman ini dan tunggu hingga file selesai terunduh.",
  },
  {
    step: "2",
    title: "Izinkan instalasi",
    description:
      'Saat diminta, izinkan "Install unknown apps" untuk browser yang kamu pakai. Kalau Play Protect muncul, ketuk "More details / Selengkapnya" lalu "Install anyway / Tetap install" — wajar untuk aplikasi sideload yang belum ada di Play Store.',
  },
  {
    step: "3",
    title: "Buka file & install",
    description:
      "Buka file APK dari notifikasi download atau folder Download, lalu ketuk Install.",
  },
  {
    step: "4",
    title: "Login & sinkronkan",
    description:
      "Buka aplikasi Ressist, login dengan akunmu, lalu sinkronkan Moodle dan Google Classroom.",
  },
];

const HIGHLIGHTS = [
  {
    icon: <Zap className="size-5" />,
    title: "Sinkron kilat",
    description:
      "Tugas dari Moodle (kuliah2.itera.ac.id) & Google Classroom masuk dalam hitungan detik.",
  },
  {
    icon: <Bell className="size-5" />,
    title: "Pengingat otomatis",
    description:
      "Dapat notifikasi sebelum deadline plus Morning Briefing tiap jam 07:00 WIB.",
  },
  {
    icon: <Smartphone className="size-5" />,
    title: "Ringan di HP",
    description:
      "Hanya sekitar 3–4 MB. Dibuat untuk dipakai harian tanpa memberatkan memori.",
  },
];

export default function AppDownload() {
  const [copied, setCopied] = useState(false);
  // Data live dari GitHub Release (sumber yang sama dengan update-checker HP),
  // di-cache sessionStorage; fallback ke konstanta di lib bila offline / rate-limit.
  const release = useLatestRelease();
  const version = release.version;
  const apkName = release.name;
  const apkPath = release.url;
  const apkSize = formatSize(release.sizeBytes);
  const apkReleased = formatDate(release.releasedIso);
  const releasePage = release.htmlUrl;
  const sha256 = release.sha256;

  const copySha = async () => {
    try {
      await navigator.clipboard.writeText(sha256 ?? "");
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      // clipboard tidak tersedia — biarkan pengguna menyalin manual
    }
  };

  return (
    <DocsLayout versionLabel={version} downloadHref="#stabil" sidebar={SIDEBAR}>
      <div className="space-y-8">
        <h1 className="font-display text-3xl sm:text-4xl font-bold tracking-tight text-black">
          Download
        </h1>

        {/* Banner peringatan */}
        <div className="bg-[#F5F5F5] border border-black/10 border-l-2 border-l-red-600 rounded-none px-5 py-4 flex gap-3">
          <TriangleAlert className="size-5 text-red-600 shrink-0 mt-0.5" />
          <div className="space-y-1.5 text-sm leading-relaxed">
            <p className="font-serif font-semibold text-red-900">
              Hanya tersedia di Android
            </p>
            <p className="font-serif text-red-800/80">
              <strong className="text-red-900">Ressist</strong> hanya tersedia
              untuk Android. Aplikasi non-Android bernama{" "}
              <strong className="text-red-900">Ressist</strong> tidak
              berafiliasi dengan proyek ini.
            </p>
          </div>
        </div>

        {/* Kartu rilis stabil */}
        <motion.section
          id="stabil"
          initial={{ opacity: 0, y: 8 }}
          animate={{ opacity: 1, y: 0 }}
          className="scroll-mt-24 bg-[#F5F5F5] border border-black/10 rounded-none p-5 sm:p-7"
        >
          <div className="flex flex-col md:flex-row md:items-center gap-6">
            <div className="flex items-center gap-4 flex-1 min-w-0">
              <img
                src="/logo-mark.png"
                alt="Logo Ressist"
                width={56}
                height={56}
                className="size-14 rounded-none object-contain shrink-0 bg-white border border-black/5"
              />
              <div className="min-w-0">
                <h2 className="font-display text-xl sm:text-2xl font-bold tracking-tight text-black">
                  Stabil
                </h2>
                <p className="font-serif text-sm text-black/50">
                  Direkomendasikan untuk kebanyakan pengguna
                </p>
              </div>
            </div>
            <div className="space-y-2 text-sm md:text-right shrink-0">
              <p className="font-serif flex md:justify-end items-center gap-2 text-black/60">
                <Tag className="size-4 text-black/30" />
                Latest release:{" "}
                <strong className="text-black">{version}</strong>
              </p>
              <p className="font-serif flex md:justify-end items-center gap-2 text-black/60">
                <CalendarDays className="size-4 text-black/30" />
                Released: <strong className="text-black">{apkReleased}</strong>
              </p>
            </div>
            <a
              href={apkPath}
              download={apkName}
              className="inline-flex items-center justify-center gap-2 h-11 px-6 rounded-none bg-[#0059D0] text-white text-sm font-medium hover:bg-[#0043A5] transition-colors shrink-0"
            >
              <Download className="size-4" />
              Ressist Stabil {version}
            </a>
          </div>
          <p className="mt-4 text-xs text-black/50">
            Requires {APK_MIN_ANDROID}. Ukuran file {apkSize}.
          </p>
        </motion.section>

        {/* Changelog */}
        <section className="space-y-3">
          <h2 className="font-display text-xl font-bold tracking-tight text-black">
            Changelog{" "}
            <span className="text-base font-medium text-black/40">
              {version}
            </span>
          </h2>
          <ul className="space-y-2">
            {CHANGELOG.map((item) => (
              <li
                key={item}
                className="flex items-start gap-2.5 text-sm text-black/70 bg-black/[0.03] px-4 py-3 rounded-none leading-relaxed"
              >
                <Check className="size-4 text-black shrink-0 mt-0.5" />
                {item}
              </li>
            ))}
          </ul>
          <p className="font-serif text-sm text-black/50">
            Riwayat lengkap perubahan aplikasi di{" "}
            <Link
              to="/change-log"
              className="text-black font-medium hover:underline"
            >
              halaman changelog
            </Link>
            .
          </p>
        </section>

        {/* Detail file */}
        <section id="detail" className="scroll-mt-24 space-y-4">
          <h2 className="font-display text-xl font-bold tracking-tight text-black">
            Detail file
          </h2>
          <div className="grid gap-3 text-sm sm:grid-cols-2">
            <div className="bg-black/[0.03] rounded-none px-4 py-3">
              <p className="text-black/40 text-xs font-medium mb-1">
                Nama file
              </p>
              <p className="font-serif text-black font-medium break-all">
                {apkName}
              </p>
            </div>
            <div className="bg-black/[0.03] rounded-none px-4 py-3">
              <p className="text-black/40 text-xs font-medium mb-1">Versi</p>
              <p className="font-serif text-black font-medium">
                {version} • {apkSize}
              </p>
            </div>
          </div>
          {sha256 && (
            <div className="bg-black/[0.03] rounded-none px-4 py-3">
              <p className="text-black/40 text-xs font-medium mb-1">
                SHA-256 (verifikasi keaslian file)
              </p>
              <div className="flex items-start gap-2">
                <code className="text-black/70 text-xs leading-relaxed break-all flex-1">
                  {sha256}
                </code>
                <button
                  type="button"
                  onClick={copySha}
                  className="shrink-0 inline-flex items-center gap-1.5 text-xs font-medium text-black hover:underline"
                >
                  {copied ? (
                    <>
                      <Check className="size-3.5" /> Tersalin
                    </>
                  ) : (
                    <>
                      <Copy className="size-3.5" /> Salin
                    </>
                  )}
                </button>
              </div>
            </div>
          )}
          <p className="text-xs text-black/50 leading-relaxed">
            {sha256 ? "SHA di atas untuk file " + apkName + ". " : ""}
            Cocokkan SHA-256 {version} dengan file{" "}
            <code className="text-black/70">SHA256SUMS.txt</code> di{" "}
            <a
              href={releasePage}
              target="_blank"
              rel="noreferrer"
              className="text-black font-medium hover:underline"
            >
              halaman rilis
            </a>
            .
          </p>
        </section>

        {/* Cara install */}
        <section id="install" className="scroll-mt-24 space-y-4">
          <div>
            <h2 className="font-display text-xl font-bold tracking-tight text-black mb-1.5">
              Cara install
            </h2>
            <p className="font-serif text-sm text-black/60 leading-relaxed">
              Karena aplikasi belum tersedia di Play Store, Android akan meminta
              izin tambahan sekali saja.
            </p>
          </div>
          <ol className="grid gap-3 sm:grid-cols-2">
            {INSTALL_STEPS.map((item, index) => (
              <motion.li
                key={item.step}
                initial={{ opacity: 0, y: 8 }}
                animate={{ opacity: 1, y: 0 }}
                transition={{ delay: index * 0.05 }}
                className="bg-white rounded-none border border-black/5 p-5"
              >
                <span className="size-8 rounded-none bg-[#0059D0] text-white text-sm font-semibold flex items-center justify-center mb-3">
                  {item.step}
                </span>
                <h3 className="font-display text-sm font-semibold text-black mb-1.5">
                  {item.title}
                </h3>
                <p className="font-serif text-sm text-black/60 leading-relaxed">
                  {item.description}
                </p>
              </motion.li>
            ))}
          </ol>
          <div className="bg-amber-50 border border-amber-200 rounded-none px-5 py-4 text-sm leading-relaxed text-amber-900">
            <p className="font-serif font-semibold mb-1">
              Kalau Play Protect muncul saat install
            </p>
            <p className="font-serif text-amber-800/90">
              Peringatan kuning “Unknown app” itu wajar untuk aplikasi sideload:
              ketuk <strong>More details / Selengkapnya</strong> lalu{" "}
              <strong>Install anyway / Tetap install</strong>. Update berikutnya
              biasanya mulus tanpa dialog lagi karena sistem mengenali
              sertifikat yang sama sebagai update resmi. Jangan matikan Play
              Protect — cukup izinkan sekali untuk aplikasi ini. Kalau yang
              muncul peringatan merah “Harmful app”, hentikan dan pastikan file
              cocok dengan SHA-256 di atas.
            </p>
          </div>
        </section>

        {/* Kenapa install */}
        <section className="space-y-4">
          <h2 className="font-display text-xl font-bold tracking-tight text-black">
            Kenapa install aplikasinya?
          </h2>
          <div className="grid gap-3 sm:grid-cols-3">
            {HIGHLIGHTS.map((item) => (
              <div
                key={item.title}
                className="bg-white rounded-none border border-black/5 p-5"
              >
                <div className="size-10 rounded-none bg-[#F5F5F5] text-black flex items-center justify-center mb-3">
                  {item.icon}
                </div>
                <h3 className="font-display text-sm font-semibold text-black mb-1.5">
                  {item.title}
                </h3>
                <p className="font-serif text-sm text-black/60 leading-relaxed">
                  {item.description}
                </p>
              </div>
            ))}
          </div>
        </section>

        {/* FAQ */}
        <section id="faq" className="scroll-mt-24 space-y-4">
          <h2 className="font-display text-xl font-bold tracking-tight text-black">
            Frequently Asked Questions
          </h2>
          <div className="grid gap-3 sm:grid-cols-2">
            <Link
              to="/faq/android"
              className="group bg-white rounded-none border border-black/5 p-5 block hover:border-black/30 hover:border-black/30 transition-all"
            >
              <h3 className="font-display text-sm font-semibold text-black flex items-center gap-1.5 mb-1.5">
                Aplikasi Android
                <ArrowRight className="size-3.5 text-black/20 transition-transform group-hover:translate-x-0.5 group-hover:text-[#0059D0]" />
              </h3>
              <p className="font-serif text-sm text-black/60 leading-relaxed">
                Aman APK, HP didukung, update, dan gagal install.
              </p>
            </Link>
            <Link
              to="/faq/general"
              className="group bg-white rounded-none border border-black/5 p-5 block hover:border-black/30 hover:border-black/30 transition-all"
            >
              <h3 className="font-display text-sm font-semibold text-black flex items-center gap-1.5 mb-1.5">
                Umum
                <ArrowRight className="size-3.5 text-black/20 transition-transform group-hover:translate-x-0.5 group-hover:text-[#0059D0]" />
              </h3>
              <p className="font-serif text-sm text-black/60 leading-relaxed">
                Biaya, akun, keamanan data, dan versi Web.
              </p>
            </Link>
          </div>
        </section>

        {/* Penutup */}
        <section className="flex items-start gap-3 bg-[#F5F5F5] rounded-none px-5 py-4">
          <Globe className="size-5 text-black shrink-0 mt-0.5" />
          <p className="font-serif text-sm text-black/60 leading-relaxed">
            Lebih suka tanpa install?{" "}
            <Link
              to="/dashboard"
              className="text-black font-medium hover:underline inline-flex items-center gap-1"
            >
              Buka dashboard Web <ArrowRight className="size-3.5" />
            </Link>{" "}
            — butuh langkah awal? Baca{" "}
            <Link
              to="/guide"
              className="text-black font-medium hover:underline"
            >
              panduan memulai
            </Link>
            .
          </p>
        </section>
      </div>
    </DocsLayout>
  );
}
