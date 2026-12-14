package inspector

// DomainKeywords memberi bobot +2 poin jika ditemukan pada bagian nama domain (tanpa TLD).
var DomainKeywords = []string{
	"slot", "togel", "gacor", "maxwin", "sbobet", "judol", "casino", "poker", "parlay", "bet88", "slot88", "jp88", "bola77", "bola88", "toto88", "toto4d", "hoki88", "cuan88", "zeus88", "mahjong88",
}

// JudolInfraPrefixes menandai subdomain API backend jaringan judol white-label yang tetap dipanggil via DNS.
var JudolInfraPrefixes = []string{
	"jp-api.", "jackpot-api.", "rtp-api.", "slot-api.", "togel-api.",
	"casino-api.", "bola-api.", "maxwin-api.", "gacor-api.", "pragmatic-api.",
	"pgsoft-api.", "bo-api.", "judol-api.",
}

// AssetKeywords memberi bobot +2 poin per kecocokan unik pada atribut URL <script src> dan <link href> (deteksi SPA).
var AssetKeywords = []string{
	"slot-game", "cock-fight", "live-casino", "fish-hunter", "sportsbook", "togel-", "sabung-ayam", "pragmatic", "pgsoft", "rtp-slot",
}

// CoreKeywords memberi bobot +1 poin per kecocokan unik pada konten halaman.
var CoreKeywords = []string{
	"togel", "live casino", "cock fight", "sportsbook", "sabung ayam", "tembak ikan", "fish hunter", "bonus new member", "mix parlay", "pragmatic play", "pg soft", "sbobet", "deposit pulsa", "idn poker", "situs judi", "judi bola", "bandar togel", "link alternatif", "situs gacor", "jadwal hoki", "anti rungkad", "wd tanpa limit", "bebas potongan",
}

// PageKeywords memberi bobot +1 poin per kecocokan unik pada title, meta, alt, dan teks body halaman.
var PageKeywords = []string{
	"slot gacor", "slot online", "situs slot", "agen slot", "bandar slot",
	"judi slot", "main slot online", "bo slot", "daftar slot online", "login slot online",
	"link slot online", "slot online terbaru", "slot online terpercaya", "slot online resmi", "slot online terbaik",
	"slot gampang menang", "slot mudah menang", "slot gampang jp", "slot gampang maxwin", "slot anti rungkad",
	"slot auto maxwin", "slot cepat menang", "slot sering kasih jp", "slot lagi gacor", "info slot hari ini",
	"slot gacor hari ini", "slot gacor malam ini", "slot gacor pagi ini", "slot gacor sore ini", "slot gacor siang ini",
	"slot gacor sekarang", "slot gacor terbaru", "slot gacor terpercaya", "slot gacor resmi", "slot gacor maxwin",
	"slot gacor gampang menang", "slot gacor anti rungkad", "slot gacor tanpa potongan", "slot gacor bet kecil", "slot gacor bet rendah",
	"slot gacor modal receh", "slot gacor deposit murah", "slot gacor deposit kecil", "slot gacor pasti bayar", "slot gacor pasti wd",
	"info slot gacor", "bocoran slot gacor", "jam gacor slot", "jadwal slot gacor", "rekomendasi slot gacor",
	"maxwin", "auto maxwin", "gampang maxwin", "mudah maxwin", "pasti maxwin",
	"pola maxwin", "situs maxwin", "link maxwin", "slot maxwin", "maxwin hari ini",
	"maxwin malam ini", "maxwin x500", "maxwin x1000", "maxwin x5000", "jp maxwin",
	"jp paus", "jackpot paus", "jackpot maxwin", "jackpot slot", "jackpot slot gacor",
	"sensational slot", "jp sensational", "mega win slot", "super win slot", "big win slot",
	"rtp live", "rtp slot", "live rtp", "bocoran rtp", "info rtp",
	"cek rtp", "link rtp", "situs rtp", "rtp tertinggi", "rtp tinggi",
	"rtp akurat", "rtp gacor", "rtp hari ini", "rtp malam ini", "rtp slot gacor",
	"rtp slot online", "rtp slot hari ini", "rtp slot tertinggi", "rtp live tertinggi", "rtp live hari ini",
	"rtp live akurat", "rtp live pragmatic", "rtp live pg soft", "persentase rtp slot", "update rtp live",
	"pola slot", "pola gacor", "pola slot gacor", "pola gacor hari ini", "pola gacor malam ini",
	"bocoran pola slot", "pola spin", "pola spin cepat", "pola spin turbo", "pola auto spin",
	"pola manual spin", "slot spin turbo", "slot spin cepat", "quick spin slot", "double chance slot",
	"dc on slot", "dc off slot", "buy spin", "buy freespin", "beli freespin",
	"freespin slot", "free spin gratis", "extra freespin", "trik main slot", "cara menang slot",
	"scatter hitam", "scatter merah", "scatter naga", "scatter emas", "scatter ungu",
	"scatter zeus", "scatter olympus", "scatter mahjong", "banjir scatter", "hujan scatter",
	"pecah scatter", "gampang scatter", "mudah scatter", "pola scatter", "pola scatter hitam",
	"slot scatter hitam", "bonus scatter", "event scatter", "klaim scatter", "freespin scatter",
	"wild biru", "wild emas", "wild naga", "pecah perkalian", "perkalian x500",
	"slot zeus", "kakek zeus", "petir zeus", "petir merah", "petir x500",
	"petir x1000", "sambar petir x500", "pecah petir merah", "slot olympus", "gates of olympus",
	"pola olympus", "pola zeus", "rtp olympus", "rtp zeus", "olympus gacor",
	"zeus gacor", "olympus maxwin", "zeus maxwin", "slot princess", "incess slot",
	"starlight princess", "pola starlight", "rtp starlight", "gatotkaca slot", "gates of gatotkaca",
	"slot mahjong", "mahjong ways", "mahjong ways 2", "mahjong ways 3", "pola mahjong",
	"pola mahjong ways", "rtp mahjong", "rtp mahjong ways", "mahjong gacor", "mahjong maxwin",
	"slot bonanza", "sweet bonanza", "bonanza gold", "pola bonanza", "sugar rush slot",
	"wild west gold", "wild bandito", "slot lucky neko", "koi gate", "aztec gems",
	"pyramid bonanza", "spaceman gacor", "slot thailand", "slot server thailand", "slot server kamboja",
	"slot server luar", "slot server vietnam", "slot server filipina", "slot server jepang", "slot server rusia",
	"slot server myanmar", "slot server hongkong", "slot server internasional", "akun pro slot", "akun pro thailand",
	"akun pro kamboja", "akun pro vietnam", "akun wso", "akun vip slot", "slot demo",
	"demo slot", "slot demo gratis", "slot demo mirip asli", "slot demo anti lag", "slot demo rupiah",
	"slot bet 100", "slot bet 200", "slot bet 400", "slot bet kecil", "slot receh",
	"anti rungkad", "slot rungkad", "obat rungkad", "anti boncos slot", "slot gacor anti boncos",
	"admin jarwo", "rtp admin jarwo", "pola admin jarwo", "bocoran admin slot", "slot gacor x500",
	"slot gacor x1000", "slot banjir petir", "slot banjir freespin", "slot gacor parah", "slot gacor abis",
	"slot gacor banget", "slot paling gacor", "game slot gacor", "daftar situs slot", "link slot gacor",
	"situs slot gacor", "agen slot gacor", "bandar slot gacor", "bo slot gacor", "judi slot gacor",
}
