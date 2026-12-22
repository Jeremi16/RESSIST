export function mapErrorToMessage(error: string): string {
  const errorMap: Record<string, string> = {
    oauth_denied: "Login dibatalkan. Silakan coba lagi.",
    "oauth_error: access_denied": "Akses ditolak. Anda membatalkan login Google.",
    missing_code_or_state: "Terjadi kesalahan teknis. Silakan coba lagi.",
    state_mismatch: "Sesi tidak valid. Silakan refresh halaman dan coba lagi.",
    exchange_failed: "Gagal menghubungkan ke Google. Silakan coba lagi.",
    userinfo_failed: "Gagal mengambil data pengguna. Silakan coba lagi.",
    google_userinfo_invalid: "Data akun Google tidak lengkap. Silakan coba akun Google lain.",
    email_domain_not_allowed: "Akun tidak diizinkan. Gunakan email domain student.itera.ac.id.",
    user_identity_conflict: "Akun Google ini bentrok dengan data akun lama. Hubungi admin.",
    user_upsert_failed: "Gagal menyimpan data pengguna. Silakan coba lagi.",
    token_upsert_failed: "Gagal menyimpan token. Silakan coba lagi.",
    server_unreachable: "Server sedang tidak terjangkau. Silakan coba lagi nanti.",
    refresh_create_failed: "Gagal membuat sesi. Silakan coba lagi.",
  };
  if (error.startsWith("oauth_error:")) {
    // Google bisa menambahkan " - <deskripsi>" di belakang kodenya.
    const oauthError = errorMap[error.split(" - ", 1)[0]];
    if (oauthError) return oauthError;
    return "Terjadi kesalahan saat login dengan Google. Silakan coba lagi.";
  }
  return errorMap[error] || error || "Terjadi kesalahan. Silakan coba lagi.";
}
