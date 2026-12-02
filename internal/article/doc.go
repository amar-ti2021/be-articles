// Package article berisi domain artikel: tipe, error domain, use case (service), dan port
// (interface) yang diimplementasikan adapter.
//
// Paket ini tidak boleh mengetahui detail penyimpanan: tidak ada SQL, tidak ada tipe driver,
// tidak ada detail pencarian khusus Postgres. Aturan itu diperiksa otomatis oleh internal/archtest.
package article
