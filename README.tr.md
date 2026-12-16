# netio.winSftpClient

[English](README.md) · **Türkçe** · [Deutsch](README.de.md) · [Русский](README.ru.md) · [Azərbaycanca](README.az.md)

Windows için yerel (native) **SFTP, FTP ve FTPS** istemcisi; **SSH terminali** de içerir. Birden fazla sunucuyu aynı anda sekmelerde açar. Aktarım kuyruğu, uzak metin dosyaları için yerleşik düzenleyici ve otomatik klasör eşitleme içerir.

![Ana pencere](docs/images/main-tr.png)

Sürüm **1.1** · Windows 10/11, Windows Server 2016 ve üstü · tek bir `.exe`; .NET, WebView2 ya da başka bir çalışma zamanı gerektirmez

## Özellikler

- **Protokoller**

  | Protokol | Varsayılan port | Not |
  | --- | --- | --- |
  | SFTP | 22 | SSH üzerinden. Parola ya da OpenSSH özel anahtarı (parolalı veya parolasız). |
  | FTP | 21 | Şifrelenmez: parola ve dosyalar ağda açık gider. |
  | FTPS, açık TLS (AUTH TLS) | 21 | Bağlantı düz başlar, sonra TLS'e geçer. |
  | FTPS, örtük TLS | 990 | Bağlantı baştan TLS'tir. |
  | SSH (terminal) | 22 | Yalnızca bir konsol penceresinde kabuk; dosya aktarımı yok. Parola ya da OpenSSH özel anahtarı. |

- **Çoklu oturum.** Her bağlantı kendi sekmesinde açılır. Her sekmenin kendi aktarım kuyruğu, eşitleme kuralları ve günlüğü vardır. Aynı sunucu birden fazla sekmede açılabilir.
- **İki panelli dosya yöneticisi.** Solda bu bilgisayar, sağda sunucu bulunur. Yeniden adlandırma, silme, klasör oluşturma ve yol kopyalama yapılabilir. SFTP'de ayrıca `chmod` yapılabilir.
- **Aktarım kuyruğu.**
  - Dosya ve klasörler yüklenir ya da indirilir. İlerleme, hız ve kalan süre gösterilir.
  - İşler iptal edilebilir ya da tekrar denenebilir.
  - Hedefte aynı boyutta olan dosyalar atlanabilir. Bu, yarıda kalan bir klasör aktarımını sürdürmek için kullanışlıdır.
  - Dosyaların değiştirilme tarihi korunur.
  - Explorer'dan sürüklenen dosyalar yüklenir.
- **Uzak dosya düzenleyici.** Sunucudaki her metin dosyası düzenlenip kaydedilebilir: `.php`, `.asp`, `.aspx`, `.py`, `.go`, `.txt`, `.json`, `.xml`, `.config` ve diğerleri. Kodlama ve satır sonları korunur. Ayrıntılar: [Uzak dosya düzenleyici](#uzak-dosya-düzenleyici).
- **Otomatik klasör eşitleme.** Bu bilgisayardaki bir klasörde yapılan değişiklikler, sunucudaki bir klasöre anında gönderilir. Ayrıntılar: [Otomatik klasör eşitleme](#otomatik-klasör-eşitleme).
- **SSH terminali.** Sunucuda bir konsol penceresinde kabuk açın: ayrı bir bağlantı olarak ya da bir SFTP bağlantısının **Terminal** düğmesiyle, aynı oturumu kullanarak. Ayrıntılar: [SSH terminali](#ssh-terminali).
- **Otomatik yeniden bağlanma.** Bağlantı koparsa önce 2 sn sonra tekrar denenir; bekleme her seferinde ikiye katlanır ve en çok 1 dk olur. Yanlış parola ya da reddedilen anahtar durumunda yeniden denenmez.
- **Sunucu doğrulaması.** SSH sunucu anahtarları ve güvenilmeyen FTPS sertifikaları ilk bağlantıda onaylatılır. Sonradan değişirlerse uyarı gösterilir ve varsayılan cevap "Hayır" olur.
- **Korunan ayarlar.** Parolalar DPAPI ile şifrelenir. İsteğe bağlı ana parola, bağlantı listesinin tamamını şifreler. Güvenilen sunucu dosyalarındaki adlar özetlenerek (hash) saklanır. Ayrıntılar: [Güvenlik](#güvenlik).
- **Beş dil.** Türkçe, English, Deutsch, Русский ve Azərbaycanca; *Ayarlar > Dil* menüsünden seçilir. İlk açılışta Windows dilinize göre seçilir.
- **Komut satırı modu.** Betikler için; 1.0 sürümüyle uyumludur.

## Ekran görüntüleri

| Uzak dosya düzenleyici (Türkçe metinli UTF-8 dosya) | Otomatik klasör eşitleme |
| --- | --- |
| ![Düzenleyici](docs/images/editor.png) | ![Eşitleme](docs/images/sync.png) |
| **Bağlantı ayarları** | **Ana parola sorusu** |
| ![Bağlantı](docs/images/connection.png) | ![Kilit](docs/images/unlock.png) |

**SSH terminali**: bir SSH bağlantısının sekmesi ve terminal pencerelerinden biri

![SSH terminali](docs/images/terminal.png)

Ana pencere diğer dillerde: [English](docs/images/main-en.png) · [Deutsch](docs/images/main-de.png) · [Русский](docs/images/main-ru.png) · [Azərbaycanca](docs/images/main-az.png)

## Başlarken

1. Programı [derleyin](#derleme) ya da bir sürüm sayfasından `netio.winSftpClient.exe` dosyasını indirin.
2. Programı açıp **Yeni bağlantı...** düğmesine tıklayın. Protokolü seçin; sunucu, kullanıcı ve parolayı (ya da anahtarı) girin.
3. Kayıtlı bir bağlantıya çift tıklayarak onu yeni bir sekmede açın.
4. İki taraftan birinde dosya seçip **Yükle** ya da **İndir** düğmesine (veya Enter'a) basın. Sunucudaki bir dosyayı düzenlemek için **F4**'e basın.

| Tuş | İşlev |
| --- | --- |
| Enter / çift tıklama | Klasöre gir ya da dosyayı karşı tarafa aktar |
| Backspace | Üst klasör |
| F2 | Yeniden adlandır |
| F4 | Seçili uzak dosyayı düzenle |
| F5 | Yenile |
| F7 | Yeni klasör |
| Del | Sil (aktarım listesinde: iptal) |
| Ctrl+N | Yeni bağlantı |
| Ctrl+W | Sekmeyi kapat |
| Ctrl+T | Etkin bağlantıda terminal aç |

## Uzak dosya düzenleyici

Sunucu panelinde bir dosya seçip **F4**'e basın, **Düzenle** düğmesine tıklayın ya da sağ tıklayıp **Düzenle**'yi seçin. Dosya kendi penceresinde açılır. Aynı anda birden fazla dosya düzenlenebilir.

- **Kodlama tanınır ve korunur.** Desteklenenler: UTF-8 (BOM'lu ya da BOM'suz), UTF-16 LE/BE, Windows-1254 ve ISO-8859-9 (Türkçe), Windows-1252, ISO-8859-1 ve ISO-8859-15 (Batı Avrupa), Windows-1251, KOI8-R ve CP866 (Kiril), Windows-1250 ve Windows-1257. Geçerli UTF-8 olmayan dosyalar Windows kod sayfanızla okunur (Türkçe bir sistemde Windows-1254). Dosya aynı kodlamayla kaydedilir; `ç ğ ı İ ö ş ü` ve diğer tüm karakterler olduğu gibi kalır.
- **Satır sonları korunur.** CRLF, LF ve eski Mac CR desteklenir. Karışık satır sonları durum çubuğunda bildirilir.
- **Kodlama menüsü.**
  - *Farklı kodlamayla yeniden aç*: Kodlama yanlış tahmin edildiyse dosya yeniden çözülür.
  - *Kaydederken kullanılacak kodlama*: Dosya başka bir kodlamaya dönüştürülür, örneğin Windows-1254'ten UTF-8'e.
  - *Satır sonu*: CRLF ile LF arasında dönüştürme yapılır.
- **Koruma önlemleri.**
  - Seçili kod sayfasında bulunmayan bir karakter varsa (ör. Windows-1254'te `ə`), kaydetme durur ve satır ile sütun gösterilir.
  - Dosya siz açtıktan sonra sunucuda değiştiyse, üzerine yazmadan önce sorulur.
  - Dosya bayt bayt aynı biçimde geri yazılamayacaksa durum çubuğunda uyarı çıkar.
  - İkili (binary) dosyalar ve 10 MB'tan büyük dosyalar açılmaz.
- **Yerinde kaydetme.** Dosya olduğu yere yazılır; sunucudaki izinleri ve sahibi değişmez. Kaydetme başarısız olursa metniniz pencerede kalır ve yeniden deneyebilirsiniz.
- **Kısayollar.** Ctrl+S kaydet · Ctrl+F bul/değiştir · F3 sonrakini bul · Ctrl+G satıra git · Ctrl+R sunucudan yeniden yükle · Ctrl+Z geri al.

## Otomatik klasör eşitleme

Bir bağlantı sekmesinde **Otomatik eşitleme** sekmesini açıp **Kural ekle** düğmesine tıklayın.

- **Bilgisayardaki klasör**: İzlenecek klasör.
- **Sunucudaki klasör**: Değişikliklerin gönderileceği klasör. Yoksa oluşturulur.
- **Tam yansı** (isteğe bağlı): Bilgisayarda silinen ya da yeniden adlandırılan öğeler sunucuda da silinir ya da yeniden adlandırılır.
- **Hariç tutulanlar**: `;` ile ayrılmış ad kalıpları, ör. `*.tmp; .git; node_modules`. Bir klasör eşleşirse içindekilerin tamamı atlanır. Office ve tarayıcı geçici dosyaları varsayılan olarak atlanır.
- **Kendiliğinden başlat**: Bağlantı açılınca kural kendiliğinden çalışır.

Kural başladığında önce iki klasör karşılaştırılır ve sunucuda eksik ya da farklı olan dosyalar gönderilir. Sonra bilgisayardaki klasör izlenir. Bir değişiklik, dosyaya yazma bittikten yaklaşık 1 saniye sonra gönderilir. Sürekli değişen bir dosya en geç 10 saniyede bir gönderilir.

- Eşitleme **tek yönlüdür**: Bu bilgisayardan sunucuya.
- Tam yansı kapalıyken sunucudan hiçbir şey silinmez.
- Bağlantı koparsa değişiklikler biriktirilir. Yeniden bağlanınca klasörler baştan karşılaştırılır; böylece hiçbir değişiklik kaçmaz.
- Başka bir programın açık tuttuğu dosyalar, serbest kalınca gönderilir.
- Bilgisayardaki klasör boş görünürken sunucudaki dolu ise hiçbir şey silinmez. Bu, örneğin bağlantısı kopmuş bir ağ sürücüsü yüzünden sunucunun boşaltılmasını önler. Tam yansı, `/` ya da giriş klasörü hedef alınarak kurulamaz.

## SSH terminali

- **İki yolla açılır.** *SSH — terminal (komut satırı)* türündeki bir bağlantı, bağlanır bağlanmaz bir kabuk açar; dosya panelleri yoktur. Bir SFTP bağlantısında **Terminal** düğmesi (ya da *Bağlantı > Terminal aç*, Ctrl+T) aynı SSH bağlantısı üzerinden, yeniden oturum açmadan bir kabuk açar. Bir bağlantıda birden fazla terminal açılabilir.
- **Kendi konsol penceresi.** Her terminal, sanal terminal (VT) kipinde çalışan bir Windows konsol penceresidir. Renkler, UTF-8 metin, Ctrl+C, ok tuşları ve `nano`, `vim`, `htop` gibi tam ekran programlar çalışır; pencerenin boyutu değiştikçe sunucuya bildirilir. Kopyalama ve yapıştırma her konsol penceresindeki gibidir.
- **Kabuk sona erdiğinde** pencere nedenini yazar: `exit`, çıkış kodu ya da kopan bağlantı. Enter yeni bir kabuk açar, Esc pencereyi kapatır. Bağlantı koptuğunda program yeniden bağlanır ve aynı pencerede yeni bir kabuk açar.
- **Kapatma.** Terminal penceresini kapatmak kabuğu da sonlandırır. Sekme kapatılınca, sorulduktan sonra o sekmenin terminal pencereleri de kapanır. SSH bağlantısının sekmesi terminalleri listeler; birine çift tıklamak penceresini öne getirir.

## Güvenlik

Ayarlar `%APPDATA%\netio.winSftpClient` klasöründe tutulur (*Ayarlar > Ayar klasörünü aç*). Önceki sürümlerin ayarları (`%APPDATA%\winSftpClient`) ilk açılışta buraya kopyalanır.

| Ne | Nasıl korunur |
| --- | --- |
| Ayar klasörü | Erişim izinleri yalnızca sizin Windows hesabınıza ve SYSTEM'e açıktır. |
| Kayıtlı parolalar ve anahtar parolaları | Windows **DPAPI** ile şifrelenir ve bu bilgisayardaki Windows hesabınıza bağlıdır. Dosya kopyalansa da başka yerde işe yaramaz. Parolalar yalnızca ilgili kutu işaretliyse kaydedilir; aksi halde her seferinde sorulur ve hiçbir yere yazılmaz. |
| Bağlantı listesi (`sessions.json`): sunucular, kullanıcılar, klasörler | Varsayılan olarak okunabilir JSON'dur. **Ana parola** belirlenirse (*Ayarlar > Ana parola belirle*) dosyanın tamamı **AES-256-GCM** ile şifrelenir. Anahtar, parolanızdan **Argon2id** ile türetilir. Program her açılışta parolayı sorar. |
| Güvenilen SSH anahtarları ve FTPS sertifikaları (`known_hosts`, `known_certs`) | Sunucu adları, OpenSSH'teki `HashKnownHosts` gibi **özetlenerek (hash)** saklanır. |

*Ayarlar > Kayıtlı parolaları sil* tüm kayıtlı parolaları tek adımda kaldırır. *Yardım > Güvenlik ve gizlilik* mevcut durumu özetler.

Terminal pencereleri programla adsız borular (anonymous pipe) üzerinden konuşur; ağ portu ya da adlandırılmış boru (named pipe) açmaz.

Kalan riskler:

- Kendi Windows hesabınızda çalışan kötü amaçlı bir program, sizin çözebildiğiniz her şeyi çözebilir ya da tuş vuruşlarınızı kaydedebilir.
- Düz FTP parolayı şifresiz gönderir; mümkünse SFTP ya da FTPS kullanın.
- Unutulan ana parola kurtarılamaz. Program şifreli dosyayı kenara alıp boş bir listeyle başlamayı önerir.

## Komut satırı

Parametreyle başlatıldığında program, 1.0 sürümündeki komut satırı yükleme aracı gibi çalışır (yalnızca SFTP). Mevcut betikler çalışmaya devam eder.

```bat
netio.winSftpClient-cli.exe -u deploy -s example.com:22 -l "C:\site" -r /var/www/site
```

| Parametre | Anlamı |
| --- | --- |
| `-u` | Kullanıcı adı |
| `-p` | Parola. Verilmemesi daha iyidir: o zaman `NETIO_SFTP_PASSWORD` ortam değişkeninden okunur ya da ekranda görünmeden sorulur. Böylece işlem listesinde ve komut geçmişinde görünmez. |
| `-s` | Sunucu, `sunucu:port` |
| `-l` | Yüklenecek yerel dosya ya da klasör |
| `-r` | Uzak klasör |
| `-hostkey` | Beklenen sunucu anahtarı parmak izi, `SHA256:...` |
| `-debug` | Ayrıntılı çıktı |
| `-version` | Sürümü yazdırıp çıkar |

**1.1'de değişen:** 1.0 sürümü her sunucu anahtarını kabul ediyordu. Artık anahtar, masaüstü uygulamasının kullandığı `known_hosts` dosyasıyla karşılaştırılır. Yeni bir sunucuya ilk kullanımda güvenilir; anahtar değişirse yükleme durur. Yeniden kurulmuş bir sunucuyu kabul etmek için parmak izini doğrulayıp `-hostkey` ile verin.

Betiklerde `netio.winSftpClient-cli.exe` dosyasını kullanın; çıktısı ve çıkış kodu (`0` başarılı, `1` hata) normal biçimde alınır. Masaüstü `.exe` dosyası da aynı parametreleri kabul eder, ancak `cmd` onun bitmesini beklemez.

## Derleme

Go 1.26 veya üstü gerekir.

```bat
build.bat
```

Bu komut `bin\netio.winSftpClient.exe` (masaüstü uygulaması) ve `bin\netio.winSftpClient-cli.exe` (aynı programın betikler için konsol sürümü) dosyalarını üretir. Düz `go build ./cmd/netio.winSftpClient` de çalışır; Windows kaynakları (manifest, simge, sürüm bilgisi) `.syso` dosyası olarak depoda bulunur. `build/app.ico`, manifest ya da `versioninfo.json` değişirse `go generate ./cmd/netio.winSftpClient` çalıştırın.

Testler süreç içinde gerçek SSH/SFTP ve FTP/FTPS sunucuları başlatır:

```bat
go test ./...
```

### Klasör yapısı

```text
cmd/netio.winSftpClient/   giriş noktası, Windows kaynakları (manifest, simge, sürüm)
internal/ui/               masaüstü arayüzü (lxn/walk, yerel Win32)
internal/remote/           SFTP / FTP / FTPS dosya sistemleri, SSH kabuğu, anahtar ve sertifika doğrulama
internal/transfer/         aktarım işleri ve kuyruk
internal/termwin/          SSH terminal penceresi (VT kipinde konsol; programa borularla bağlı)
internal/syncer/           otomatik klasör eşitleme (ReadDirectoryChangesW)
internal/textenc/          düzenleyici için kodlama ve satır sonu işleme
internal/config/           kayıtlı bağlantılar, DPAPI, ana parola, ayarlar
internal/i18n/             çeviriler (catalog_*.go) ve metin çıkarıcı
internal/cli/              komut satırı modu
internal/appinfo/          ad, sürüm, ayar klasörü
build/                     simge ve manifest
tools/                     simge üretici, çeviri yardımcısı
```

### Çeviriler

Kaynak koddaki Türkçe metin, çevirinin anahtarıdır (gettext usulü). Henüz Almancası olmayan metinleri listelemek için:

```bat
go run ./tools/i18n missing de
```

Çevirileri `internal/i18n/catalog_de.go` dosyasına ekleyin. `go test ./internal/i18n` şu durumlarda başarısız olur: eksik ya da kullanılmayan çeviri, uyuşmayan `%` biçimleri, çeviri için işaretlenmemiş Türkçe arayüz metni.

## Kısıtlar

- PuTTY `.ppk` anahtarları doğrudan okunmaz. PuTTYgen'de *Conversions > Export OpenSSH key* ile dönüştürün.
- FTP ve FTPS'te izinler değiştirilemez ve listelenmez.
- FTP yalnızca pasif modda çalışır. Veri bağlantısı, sunucunun bildirdiği adrese değil bağlanılan adrese açılır; bu, NAT arkasındaki sunucularda sorun çıkmasını önler.
- Yerel dosyaları silmek onları Geri Dönüşüm Kutusu'na taşımaz, kalıcı olarak siler. Her silmeden önce onay istenir.

## Lisans

netio.winSftpClient, [Commons Clause koşullu Apache License 2.0](LICENSE) ile lisanslanmıştır.

- Programı ücretsiz kullanabilir, kopyalayabilir ve değiştirebilirsiniz; şirket içinde kullanım da buna dahildir.
- Satış hakkı lisansa dahil değildir. Yazılımın kendisini ya da değerini tamamen veya büyük ölçüde ondan alan ücretli bir ürün veya hizmeti (ücretli barındırma ve destek dahil) satmak için yazarın ayrıca izin vermesi gerekir. İletişim: <https://alptekin.sunnetci.net>

Bağlayıcı olan lisans metnidir; bu özet yalnızca kolaylık içindir. Programın kullandığı üçüncü taraf kütüphaneler kendi lisanslarına tabidir.

---

© 2026 Alptekin Sünnetci · <https://alptekin.sunnetci.net>
