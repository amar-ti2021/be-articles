package seedgen

import "strings"

const numTopics = 10

var topicNames = [numTopics]string{"ekonomi", "politik", "teknologi", "olahraga", "kesehatan", "pendidikan", "kuliner", "hukum", "lingkungan", "hiburan"}

func f(s string) []string { return strings.Fields(s) }

// Kata benda per topik, diurutkan dari yang paling sering dipakai (peringkat Zipf = urutan).
var topicNounsID = [numTopics][]string{
	f("pajak inflasi anggaran investasi ekspor impor saham bursa pasar subsidi harga laba rugi utang kredit bank bunga rupiah dividen pabrik koperasi pedagang omzet tarif devisa obligasi pengangguran upah industri"),
	f("pemilu presiden menteri parlemen partai koalisi kampanye kebijakan gubernur bupati suara pemilih oposisi sidang reformasi konstitusi pemerintah kabinet demonstrasi diplomasi sanksi anggota fraksi mosi perundingan"),
	f("aplikasi perangkat jaringan server algoritma data sensor robot baterai prosesor enkripsi peretas layanan platform pembaruan sistem sinyal satelit internet kamera layar chip inovasi"),
	f("pertandingan pemain pelatih gol liga turnamen juara klub stadion wasit skor kompetisi atlet medali final semifinal penyerang kiper tendangan bulutangkis renang maraton latihan cedera transfer"),
	f("pasien dokter klinik vaksin obat penyakit gizi virus wabah diabetes jantung kanker imunisasi apotek terapi gejala diagnosis operasi stunting kebugaran tidur stres"),
	f("siswa guru sekolah kurikulum universitas beasiswa mahasiswa ujian kelulusan dosen penelitian jurnal skripsi literasi pelatihan sertifikat kampus akreditasi pelajaran seminar"),
	f("resep masakan nasi sambal rendang soto bakso warung restoran kopi teh bumbu dapur koki jajanan kue gorengan sayur ikan ayam tempe"),
	f("pengadilan hakim jaksa terdakwa korupsi putusan penyidik tersangka vonis pasal gugatan saksi banding penjara pidana perdata mediasi kuasa advokat bukti penyelidikan"),
	f("hujan banjir kemarau gempa hutan sampah emisi sungai laut pantai gunung erupsi polusi energi surya angin satwa konservasi cuaca suhu longsor"),
	f("film musik konser penyanyi aktor sutradara festival pameran seni teater novel penulis album lagu drama serial penonton tradisi batik wayang"),
}

var topicNounsEN = [numTopics][]string{
	f("tax inflation budget investment export import stock exchange market subsidy price profit loss debt credit bank interest currency dividend factory cooperative merchant revenue tariff reserve bond unemployment wage industry startup"),
	f("election president minister parliament party coalition campaign policy governor mayor vote voter opposition session reform constitution government cabinet protest diplomacy sanction senator faction motion negotiation treaty ballot"),
	f("application device network server algorithm data sensor robot battery processor encryption hacker service platform update system signal satellite internet camera display chip innovation cloud software model"),
	f("match player coach goal league tournament champion club stadium referee score competition athlete medal final semifinal striker goalkeeper penalty badminton swimming marathon training injury transfer season"),
	f("patient doctor hospital vaccine medicine disease nutrition virus outbreak clinic diabetes heart cancer immunization pharmacy therapy symptom diagnosis surgery fitness sleep stress treatment"),
	f("student teacher school curriculum university scholarship exam graduation professor research journal thesis literacy training certificate campus accreditation lesson seminar tuition"),
	f("recipe dish rice sauce stew soup meatball restaurant coffee tea spice kitchen chef snack cake vegetable fish chicken noodle dessert bakery"),
	f("court judge prosecutor defendant corruption verdict investigator suspect sentence article lawsuit witness appeal prison criminal civil mediation attorney evidence investigation"),
	f("rain flood drought earthquake forest waste emission river ocean coast mountain eruption pollution energy solar wind wildlife conservation weather temperature landslide"),
	f("movie music concert singer actor director festival exhibition art theater novel author album song drama series audience tradition fashion gallery"),
}

var generalNounsID = f("orang warga masyarakat kota desa wilayah daerah negara dunia waktu tahun hari malam pagi sore acara kegiatan program laporan hasil rencana masalah solusi dampak perubahan kerja anak keluarga rumah jalan kendaraan sumber kabar peristiwa kejadian pihak lembaga komunitas proyek target kondisi situasi upaya langkah")
var generalNounsEN = f("people citizen community city village region area country world time year day night morning evening event activity program report result plan problem solution impact change work child family home road vehicle source news incident party institution project target condition situation effort step")

// Akar kata kerja bahasa Indonesia untuk diturunkan (meN-, di-, -kan, peN-an, ter-, ber-).
var verbRootsID = f("baca tulis kirim lihat ambil beli jual pilih bahas tolak terima buka tutup ubah tambah kurang mulai ajar latih bangun periksa cari temu tanya jawab umum tunda batal atur capai hadir jaga kelola dukung tangani siap sebar ikut bagi lapor catat ukur uji dapat bawa pakai")

var verbsENRegular = f("discuss reject accept open close change add reduce start train build check search ask answer announce delay cancel arrange reach attend guard manage support handle prepare share report record measure test use join")

type irregular struct{ base, past, part string }

var verbsENIrregular = []irregular{
	{"read", "read", "read"}, {"write", "wrote", "written"}, {"send", "sent", "sent"}, {"take", "took", "taken"},
	{"buy", "bought", "bought"}, {"sell", "sold", "sold"}, {"choose", "chose", "chosen"}, {"find", "found", "found"},
	{"bring", "brought", "brought"}, {"get", "got", "gotten"}, {"see", "saw", "seen"}, {"give", "gave", "given"},
}

var adjID = f("baru lama besar kecil penting utama terbaru tinggi rendah cepat lambat aman murah mahal luas sempit kuat lemah terbuka resmi nasional lokal global digital sederhana kompleks stabil sulit mudah")
var adjEN = f("new old large small important main latest high low fast slow safe cheap expensive wide narrow strong weak open official national local global digital simple complex stable difficult easy")

var funcID = f("yang dan di ke dari untuk dengan pada adalah itu ini akan telah sudah belum juga atau tetapi namun karena sehingga jika saat ketika bahwa oleh dalam antara sebagai para tidak ada sedang hanya lebih sangat")
var funcEN = f("the of and to in is that for with as on at by it this be are was were from or but not have has had will would can their which more")

var places = []string{"Jakarta", "Bandung", "Surabaya", "Medan", "Makassar", "Semarang", "Yogyakarta", "Denpasar", "Palembang", "Balikpapan", "Pontianak", "Manado", "Padang", "Malang", "Bogor", "Depok", "Bekasi", "Tangerang", "Pekanbaru", "Banjarmasin", "Kupang", "Jayapura", "Mataram", "Ambon", "Batam", "Solo", "Cirebon", "Singapore", "London", "Tokyo", "Sydney", "Berlin", "Seoul", "Dubai", "Paris", "New York", "Kuala Lumpur", "Bangkok", "Manila"}

var firstID = f("Budi Siti Agus Dewi Rina Eko Sari Andi Wawan Yuni Hendra Lestari Fajar Putri Dian Rizki Ayu Bambang Nia Joko Tono Maya Dedi Indah Rahmat Wulan Surya Adit Citra Gilang Mega Taufik Intan Bagas Nurul Reza Fitri Hadi Lina Arif Kartika")
var lastID = f("Santoso Aminah Wijaya Lestari Pratama Hidayat Saputra Kusuma Nugroho Wulandari Setiawan Rahayu Susanto Purnama Maharani Firmansyah Anggraini Gunawan Permana Utami Halim Siregar Nasution Simanjuntak Tanjung Lubis Harahap Pangestu Kurniawan Hartono Salim Rahman Fauzi Handayani Suryani Mahendra")
var firstEN = f("John Mary James Linda Robert Emily David Sarah Michael Laura Daniel Anna Peter Grace Thomas Kate Mark Julia")
var lastEN = f("Smith Johnson Williams Brown Taylor Miller Davis Wilson Moore Clark Walker Hall Young King Wright Scott Green Baker")

var monthsID = [12]string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
var monthsEN = [12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
var weekdaysID = [7]string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}
var weekdaysEN = [7]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}

var orgPrefixID = f("Kementerian Dinas Badan Asosiasi Universitas Bank Komisi Lembaga Yayasan Koperasi")
var orgPrefixEN = f("Ministry Institute Association Group Bank Commission Foundation Council Agency Union")

// Sisipan campur kode: istilah Inggris yang lazim muncul di teks Indonesia.
var codeSwitch = []string{"meeting", "update", "deadline", "budget", "startup", "online", "launching", "review", "project", "target", "feedback", "event", "trending", "viral", "sharing", "work from home", "booster", "briefing", "roadmap", "stakeholder", "benchmark", "workshop", "talkshow", "rebranding"}

var emojis = []string{"😀", "👍", "🔥", "🙏", "😂", "❤️", "👏", "🎉", "🇮🇩", "📈"}

// Penanda frasa penghubung dan kata kerja bantu yang dipakai kerangka kalimat.
var speechVerbsID = f("mengatakan menyatakan menjelaskan menegaskan mengungkapkan menyebutkan menambahkan")
var speechVerbsEN = f("said stated explained stressed revealed noted added")
