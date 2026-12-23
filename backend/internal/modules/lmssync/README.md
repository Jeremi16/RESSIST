# lmssync — Daily Batch LMS Sync

> Lokasi: `internal/modules/lmssync/` | Dipanggil di `cmd/api/main.go` | Tidak punya HTTP routes

Tanggung jawab: cron-driven batch sync untuk keep `events` fresh walau user tidak login. Menandai tugas Moodle yang sudah done sebagai completed + memperbarui `available_class_codes`.

## Struktur File

| File | Peran |
|------|-------|
| `service.go` | `Service{cfg,db,cal *calendar.Service}` — `SyncBatch(ctx)` batch 200, concurrency 2, `FOR UPDATE SKIP LOCKED` |
| `scheduler.go` | `Scheduler{svc, cron WIB}` — `Start(ctx)` `AddFunc(LMS_SYNC_CRON)` → `SyncBatch` dengan timeout 10m |

## Flow — `SyncBatch`

1. Klaim atomik `UPDATE ... RETURNING` (`FOR UPDATE SKIP LOCKED`, klaim 15 menit) atas user yang provider-nya berumur lebih dari `LMS_SYNC_INTERVAL_HOURS`. Diulang sampai tidak ada yang tersisa.
2. Provider yang gagal dicoba lagi dengan jeda eksponensial (maksimal 24 jam), sehingga akun rusak tidak menghabiskan antrean. `reauth_required` langsung menunggu 24 jam.
3. Semaphore `LMS_SYNC_CONCURRENCY` + timeout per user.
4. Hasil dicatat di `users.{moodle,google}_sync_error`, `_sync_failed_at`, `_sync_failures`, dan di metrik `ressist_lms_sync_*`.

## Scheduler — `scheduler.go`

```go
sched := lmssync.New(cfg, db, container.Calendar.Service)
go sched.Start(bgCtx) // cron WIB default "*/15 * * * *"
```

*   `Start(ctx)` memblokir sampai `ctx` selesai, lalu membatalkan batch yang berjalan dan menunggunya. Tick yang tumpang tindih dilewati.
*   Dihidupkan hanya jika `LMS_SYNC_ENABLED=true` (`cmd/api/main.go`).

## Config

| Var | Default | Deskripsi |
|-----|---------|-----------|
| `LMS_SYNC_ENABLED` | `true` | Enable scheduler |
| `LMS_SYNC_CRON` | `*/15 * * * *` | Cron spec WIB |
| `LMS_SYNC_INTERVAL_HOURS` | `6` | Umur data sebelum user disync lagi |
| `LMS_SYNC_BATCH_SIZE` | `200` | User per klaim; satu tick mengklaim sampai habis |
| `LMS_SYNC_CONCURRENCY` | `2` | Goroutine paralel |
| `LMS_SYNC_TIMEOUT_SECONDS` | `90` | Per-user timeout |

## Dependencies

`*config.Config, *gorm.DB, *calendar.Service`. Tidak ada HTTP layer.

## Observasi

Metrik `ressist_lms_sync_*` di `GET /metrics`; aturan alert siap pakai di `ops/monitoring/alerts.yml`.
