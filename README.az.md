# netio.winSftpClient

[English](README.md) · [Türkçe](README.tr.md) · [Deutsch](README.de.md) · [Русский](README.ru.md) · **Azərbaycanca**

**SFTP, FTP və FTPS** üçün Windows-un yerli (native) klienti, **SSH terminalı** ilə. Bir neçə serveri eyni anda vərəqlərdə açır; köçürmə növbəsi, uzaq mətn faylları üçün daxili redaktor və avtomatik qovluq sinxronlaşdırması var.

![Əsas pəncərə](docs/images/main-az.png)

Versiya **1.1** · Windows 10/11, Windows Server 2016 və ya daha yeni · tək `.exe` faylı; .NET, WebView2 və ya başqa icra mühiti quraşdırmaq lazım deyil

## Xüsusiyyətlər

- **Protokollar**

  | Protokol | Standart port | Qeydlər |
  | --- | --- | --- |
  | SFTP | 22 | SSH üzərindən. Parol və ya OpenSSH şəxsi açarı (parollu və ya parolsuz). |
  | FTP | 21 | Şifrələnmir: parol və fayllar şəbəkədə açıq mətn kimi ötürülür. |
  | FTPS, aşkar (AUTH TLS) | 21 | Açıq mətnlə başlayır, sonra TLS-ə keçir. |
  | FTPS, qeyri-aşkar | 990 | Əvvəldən TLS. |
  | SSH (terminal) | 22 | Yalnız konsol pəncərəsində qabıq; fayl köçürmə yoxdur. Parol və ya OpenSSH şəxsi açarı. |

- **Eyni anda bir neçə seans.** Hər bağlantı öz vərəqində, öz köçürmə növbəsi, sinxronlaşdırma qaydaları və jurnalı ilə açılır. Eyni server bir neçə vərəqdə açıla bilər.
- **İki panelli fayl meneceri.** Solda bu kompüter, sağda server. Faylların adını dəyişə, onları silə, qovluq yarada və yolu kopyalaya bilərsiniz. SFTP-də `chmod` da mümkündür.
- **Köçürmə növbəsi.** Fayl və qovluqları yükləyin və endirin; gediş, sürət və qalan vaxt göstərilir. Tapşırıqları ləğv etmək və ya yenidən cəhd etmək olar. Hədəfdə eyni ölçüdə olan faylları buraxa bilərsiniz; bu, yarımçıq qalmış qovluq köçürməsini davam etdirmək üçün faydalıdır. Dəyişdirilmə vaxtları qorunur. Explorer-dən sürüklənən fayllar yüklənir.
- **Uzaq fayl redaktoru.** Serverdəki istənilən mətn faylını redaktə edib geri yadda saxlayın: `.php`, `.asp`, `.aspx`, `.py`, `.go`, `.txt`, `.json`, `.xml`, `.config` və başqaları. Kodlaşdırma və sətir sonları qorunur. Bax: [Uzaq fayl redaktoru](#uzaq-fayl-redaktoru).
- **Avtomatik qovluq sinxronlaşdırması.** Bu kompüterdəki qovluqda edilən dəyişikliklər dərhal serverdəki qovluğa göndərilir. Bax: [Avtomatik qovluq sinxronlaşdırması](#avtomatik-qovluq-sinxronlaşdırması).
- **SSH terminalı.** Serverdə konsol pəncərəsində qabıq açın: ayrıca bağlantı kimi və ya SFTP bağlantısının **Terminal** düyməsi ilə, eyni girişdən istifadə edərək. Bax: [SSH terminalı](#ssh-terminalı).
- **Avtomatik yenidən qoşulma.** Bağlantı qırılarsa, proqram 2 san. sonra yenidən cəhd edir; gözləmə müddəti hər dəfə iki qat artır, ən çoxu 1 dəq. olur. Yanlış paroldan və ya rədd edilmiş açardan sonra yenidən cəhd edilmir.
- **Serverin yoxlanılması.** SSH server açarları və Windows-un etibar etmədiyi FTPS sertifikatları ilk istifadədə təsdiq üçün göstərilir. Sonradan dəyişsələr, xəbərdarlıq görünür və standart cavab "Xeyr" olur.
- **Qorunan parametrlər.** Parollar DPAPI ilə şifrələnir. İstəyə bağlı əsas parol bütün bağlantı siyahısını şifrələyir. Etibar fayllarındakı server adları heş şəklində saxlanılır. Bax: [Təhlükəsizlik](#təhlükəsizlik).
- **Beş dil.** Türkçe, English, Deutsch, Русский və Azərbaycanca; *Parametrlər > Dil* menyusunda. İlk açılışda Windows dilinə uyğun dil seçilir.
- **Komanda sətri rejimi** skriptlər üçün; 1.0 versiyası ilə uyğundur.

## Ekran görüntüləri

| Uzaq fayl redaktoru (türkcə mətnli UTF-8 faylı) | Avtomatik qovluq sinxronlaşdırması |
| --- | --- |
| ![Redaktor](docs/images/editor.png) | ![Sinxronlaşdırma](docs/images/sync.png) |
| **Bağlantı parametrləri** | **Əsas parol sorğusu** |
| ![Bağlantı](docs/images/connection.png) | ![Kilidin açılması](docs/images/unlock.png) |

**SSH terminalı**: SSH bağlantısının vərəqi və terminal pəncərələrindən biri

![SSH terminalı](docs/images/terminal.png)

Əsas pəncərə digər dillərdə: [English](docs/images/main-en.png) · [Türkçe](docs/images/main-tr.png) · [Deutsch](docs/images/main-de.png) · [Русский](docs/images/main-ru.png)

## İşə başlama

1. Proqramı [kompilyasiya edin](#kompilyasiya) və ya buraxılış (release) səhifəsindən `netio.winSftpClient.exe` faylını endirin.
2. Proqramı açın və **Yeni bağlantı...** düyməsini basın. Protokolu seçin, sonra serveri, istifadəçini və parolu (və ya açarı) daxil edin.
3. Saxlanmış bağlantını yeni vərəqdə açmaq üçün onun üzərinə iki dəfə klikləyin.
4. İstənilən tərəfdə faylları seçin və **Yüklə** və ya **Endir** düyməsini (və ya Enter) basın. Serverdəki faylı redaktə etmək üçün **F4** basın.

| Düymə | Əməl |
| --- | --- |
| Enter / iki dəfə klik | Qovluğu aç və ya faylı digər tərəfə köçür |
| Backspace | Yuxarı qovluq |
| F2 | Adını dəyiş |
| F4 | Seçilmiş uzaq faylı redaktə et |
| F5 | Yenilə |
| F7 | Yeni qovluq |
| Del | Sil (köçürmə siyahısında: ləğv et) |
| Ctrl+N | Yeni bağlantı |
| Ctrl+W | Vərəqi bağla |
| Ctrl+T | Aktiv bağlantıda terminal aç |

## Uzaq fayl redaktoru

Server panelində faylı seçib **F4** basın, **Redaktə et** düyməsini basın və ya sağ klikləyib **Redaktə et** seçin. Fayl öz pəncərəsində açılır. Eyni anda bir neçə faylı redaktə edə bilərsiniz.

- **Kodlaşdırma tanınır və qorunur.** Dəstəklənənlər: UTF-8 (BOM ilə və ya BOM-suz), UTF-16 LE/BE, Windows-1254 və ISO-8859-9 (türk), Windows-1252, ISO-8859-1 və ISO-8859-15 (Qərbi Avropa), Windows-1251, KOI8-R və CP866 (kiril), Windows-1250 və Windows-1257. Düzgün UTF-8 olmayan fayllar Windows kod səhifəniz ilə oxunur (məsələn, türk sistemində Windows-1254). Fayl eyni kodlaşdırma ilə yadda saxlanılır, buna görə `ç ğ ı İ ö ş ü` və digər bütün simvollar olduğu kimi qalır.
- **Sətir sonları qorunur.** CRLF, LF və köhnə Mac CR dəstəklənir. Qarışıq sətir sonları olan fayllar barədə vəziyyət sətrində məlumat verilir.
- **Kodlaşdırma menyusu.** *Başqa kodlaşdırma ilə yenidən aç* kodlaşdırma səhv təxmin edilibsə, faylı yenidən oxuyur. *Yadda saxlama kodlaşdırması* faylı başqa kodlaşdırmaya çevirir, məsələn, Windows-1254-dən UTF-8-ə. *Sətir sonu* CRLF ilə LF arasında çevirir.
- **Qoruyucu tədbirlər.**
  - Seçilmiş kod səhifəsində olmayan simvol varsa (məsələn, Windows-1254-də `ə`), yadda saxlama dayanır və sətir ilə sütun göstərilir.
  - Siz açdıqdan sonra fayl serverdə dəyişibsə, üzərinə yazmazdan əvvəl sizdən soruşulur.
  - Fayl bayt-bayt eyni şəkildə oxunub geri yazıla bilmirsə, vəziyyət sətri xəbərdarlıq edir.
  - Binar fayllar və 10 MB-dan böyük fayllar açılmır.
- **Yerində yadda saxlama.** Fayl olduğu yerə yazılır, buna görə serverdəki icazələri və sahibi dəyişmir. Yadda saxlama alınmazsa, mətniniz pəncərədə qalır və yenidən cəhd edə bilərsiniz.
- **Qısayollar.** Ctrl+S Yadda saxla · Ctrl+F Tap / əvəz et · F3 Növbətini tap · Ctrl+G Sətrə keç · Ctrl+R Serverdən yenidən yüklə · Ctrl+Z Geri qaytar.

## Avtomatik qovluq sinxronlaşdırması

Bağlantı vərəqində **Avtomatik sinxronlaşdırma** vərəqini açın və **Qayda əlavə et** düyməsini basın.

- **Kompüterdəki qovluq**: izlənəcək qovluq.
- **Serverdəki qovluq**: dəyişikliklərin göndəriləcəyi qovluq. Yoxdursa, yaradılır.
- **Tam güzgü** (istəyə bağlı): kompüterdə silinən və ya adı dəyişdirilən elementlər serverdə də silinir və ya adı dəyişdirilir.
- **İstisnalar**: `;` ilə ayrılmış ad şablonları, məsələn, `*.tmp; .git; node_modules`. Qovluq şablona uyğun gələrsə, onun içindəki hər şey buraxılır. Office və brauzerlərin müvəqqəti faylları standart olaraq buraxılır.
- **Bu bağlantı açılanda avtomatik başlat**: qayda bağlantı açılanda işə düşür.

Qayda başlayanda əvvəlcə iki qovluğu müqayisə edir və serverdə çatışmayan və ya fərqli olan faylları göndərir. Sonra kompüterdəki qovluğu izləyir. Dəyişiklik fayl yazıldıqdan təxminən bir saniyə sonra göndərilir. Daim dəyişən fayl ən azı 10 saniyədə bir göndərilir.

- Sinxronlaşdırma **birtərəflidir**: bu kompüterdən serverə.
- Tam güzgü olmadan serverdə heç nə silinmir.
- Bağlantı qırılarsa, dəyişikliklər toplanır. Yenidən qoşulduqdan sonra qovluqlar yenidən müqayisə olunur, buna görə heç bir dəyişiklik itmir.
- Başqa proqramın kilidlədiyi fayllar kilid açılan kimi göndərilir.
- Kompüterdəki qovluq boş görünürsə, serverdəki isə boş deyilsə, heç nə silinmir. Bu, məsələn, şəbəkə diski ayrıldıqda serveri qoruyur. Tam güzgü `/` və ya ev qovluğu üçün qurula bilməz.

## SSH terminalı

- **Açmağın iki yolu.** *SSH — terminal (əmr sətri)* tipli bağlantı qoşulan kimi qabıq açır; onun fayl panelləri yoxdur. SFTP bağlantısında **Terminal** düyməsi (və ya *Bağlantı > Terminal aç*, Ctrl+T) eyni SSH bağlantısı üzərindən, yenidən daxil olmadan qabıq açır. Bir bağlantıda bir neçə terminal ola bilər.
- **Öz konsol pəncərəsi.** Hər terminal virtual terminal (VT) rejimində işləyən Windows konsol pəncərəsidir. Rənglər, UTF-8 mətn, Ctrl+C, ox düymələri və `nano`, `vim`, `htop` kimi tam ekran proqramlar işləyir; pəncərənin ölçüsü dəyişdikcə serverə bildirilir. Kopyalama və yapışdırma istənilən konsol pəncərəsindəki kimidir.
- **Qabıq başa çatanda** pəncərə səbəbini yazır: `exit`, çıxış kodu və ya kəsilən bağlantı. Enter yeni qabıq açır, Esc pəncərəni bağlayır. Bağlantı kəsiləndə proqram yenidən qoşulur və eyni pəncərədə yeni qabıq açır.
- **Bağlama.** Terminal pəncərəsini bağlamaq onun qabığını da bitirir. Vərəq bağlananda, soruşduqdan sonra, onun terminal pəncərələri də bağlanır. SSH bağlantısının vərəqi terminalları siyahılayır; ikiqat klik pəncərəni önə gətirir.

## Təhlükəsizlik

Parametrlər `%APPDATA%\netio.winSftpClient` qovluğunda saxlanılır (*Parametrlər > Parametrlər qovluğunu aç*). Əvvəlki versiyaların parametrləri (`%APPDATA%\winSftpClient`) ilk açılışda bura kopyalanır.

| Nə | Necə qorunur |
| --- | --- |
| Qovluq | İcazələri yalnız sizin Windows hesabınıza və SYSTEM-ə giriş verir. |
| Saxlanmış parollar və açar parolları | Windows **DPAPI** ilə şifrələnir və bu kompüterdəki Windows hesabınıza bağlıdır. Kopyalanmış fayl başqa yerdə yararsızdır. Parollar yalnız müvafiq qutunu işarələdikdə yadda saxlanılır; əks halda hər dəfə soruşulur və heç nə yazılmır. |
| Bağlantı siyahısı (`sessions.json`): serverlər, istifadəçilər və qovluqlar | Standart olaraq oxuna bilən JSON. **Əsas parol** təyin edildikdə (*Parametrlər > Əsas parolu təyin et...*) bütün fayl **AES-256-GCM** ilə şifrələnir; açar paroldan **Argon2id** ilə törədilir. Proqram hər açılışda parolu soruşur. |
| Etibar edilən SSH açarları və FTPS sertifikatları (`known_hosts`, `known_certs`) | Server adları OpenSSH-in `HashKnownHosts` ilə etdiyi kimi **heş** şəklində saxlanılır. |

*Parametrlər > Saxlanmış parolları sil...* bütün saxlanmış parolları bir addımda silir. *Kömək > Təhlükəsizlik və məxfilik* cari vəziyyəti qısaca göstərir.

Terminal pəncərələri proqramla anonim kanallar (anonymous pipe) üzərindən əlaqə saxlayır; şəbəkə portu və ya adlı kanal (named pipe) açmır.

Qalan risklər: öz Windows hesabınızda işləyən zərərli proqram sizin deşifrə edə bildiyiniz hər şeyi deşifrə edə və ya basdığınız düymələri qeydə ala bilər. Adi FTP parolu şifrələnmədən göndərir, buna görə SFTP və ya FTPS seçin. Unudulmuş əsas parolu bərpa etmək mümkün deyil. Proqram şifrələnmiş faylı kənara qoyub boş siyahı ilə başlaya bilər.

## Komanda sətri

Proqram parametrlərlə başladılanda 1.0 versiyasının komanda sətri yükləyicisi kimi işləyir (yalnız SFTP), buna görə mövcud skriptlər işləməyə davam edir.

```bat
netio.winSftpClient-cli.exe -u deploy -s example.com:22 -l "C:\site" -r /var/www/site
```

| Parametr | Mənası |
| --- | --- |
| `-u` | İstifadəçi adı |
| `-p` | Parol. Bunu verməmək daha yaxşıdır: onda parol `NETIO_SFTP_PASSWORD` mühit dəyişənindən oxunur və ya ekranda göstərilmədən soruşulur, beləliklə proseslər siyahısında və ya shell tarixçəsində görünmür. |
| `-s` | Server, `host:port` |
| `-l` | Yüklənəcək yerli fayl və ya qovluq |
| `-r` | Uzaq qovluq |
| `-hostkey` | Gözlənilən server açarının barmaq izi, `SHA256:...` |
| `-debug` | Ətraflı çıxış |
| `-version` | Versiyanı göstər və çıx |

**1.1-də dəyişiklik:** 1.0 versiyası istənilən server açarını qəbul edirdi. İndi açar masaüstü proqramın istifadə etdiyi eyni `known_hosts` faylı ilə yoxlanılır. Yeni serverə ilk istifadədə etibar edilir, dəyişmiş açar isə yükləməni dayandırır. Yenidən quraşdırılmış serveri qəbul etmək üçün onun barmaq izini yoxlayın və `-hostkey` ilə verin.

Skriptlərdə `netio.winSftpClient-cli.exe` istifadə edin: onun çıxışı və çıxış kodu (`0` uğur, `1` xəta) adi qaydada işləyir. Masaüstü `.exe` eyni parametrləri qəbul edir, lakin `cmd` onun bitməsini gözləmir.

## Kompilyasiya

Go 1.26 və ya daha yeni versiya tələb olunur.

```bat
build.bat
```

Bu, `bin\netio.winSftpClient.exe` (masaüstü proqram) və `bin\netio.winSftpClient-cli.exe` (eyni proqramın skriptlər üçün konsol versiyası) fayllarını yaradır. Sadə `go build ./cmd/netio.winSftpClient` də işləyir, çünki Windows resursları (manifest, ikon, versiya məlumatı) `.syso` faylı kimi repozitoriyadadır. `build/app.ico`, manifest və ya `versioninfo.json` dəyişdikdən sonra `go generate ./cmd/netio.winSftpClient` əmrini icra edin.

Testlər real SSH/SFTP və FTP/FTPS serverlərini proses daxilində işə salır:

```bat
go test ./...
```

### Layihənin strukturu

```text
cmd/netio.winSftpClient/   giriş nöqtəsi, Windows resursları (manifest, ikon, versiya)
internal/ui/               masaüstü interfeys (lxn/walk, yerli Win32)
internal/remote/           SFTP / FTP / FTPS fayl sistemləri, SSH qabığı, server açarı və sertifikat yoxlaması
internal/transfer/         köçürmə tapşırıqları və növbə
internal/termwin/          SSH terminal pəncərəsi (VT rejimində konsol, proqramla kanallarla bağlı)
internal/syncer/           avtomatik qovluq sinxronlaşdırması (ReadDirectoryChangesW)
internal/textenc/          redaktor üçün kodlaşdırma və sətir sonlarının emalı
internal/config/           saxlanmış bağlantılar, DPAPI, əsas parol, parametrlər
internal/i18n/             tərcümələr (catalog_*.go) və mətn çıxarıcısı
internal/cli/              komanda sətri rejimi
internal/appinfo/          ad, versiya, parametrlər qovluğu
build/                     ikon və manifest
tools/                     ikon generatoru, tərcümə köməkçisi
```

### Tərcümələr

Mənbə kodundakı türkcə mətn tərcümənin açarıdır (gettext üslubunda). Hələ alman dilinə tərcüməsi olmayan mətnləri siyahıya almaq üçün:

```bat
go run ./tools/i18n missing de
```

Tərcümələri `internal/i18n/catalog_de.go` faylına əlavə edin. `go test ./internal/i18n` bu hallarda uğursuz olur: çatışmayan və ya istifadə olunmayan tərcümə, uyğun gəlməyən `%` formatları, tərcümə üçün işarələnməmiş türkcə interfeys mətni.

## Məhdudiyyətlər

- PuTTY `.ppk` açarları birbaşa oxunmur. Onları PuTTYgen-də *Conversions > Export OpenSSH key* ilə çevirin.
- FTP və FTPS-də icazələri dəyişmək olmur və onlar siyahıda göstərilmir.
- FTP yalnız passiv rejimdə işləyir. Məlumat bağlantıları serverin elan etdiyi ünvana deyil, qoşulduğunuz ünvana açılır; bu, NAT problemlərinin qarşısını alır.
- Yerli faylların silinməsi onları Zibil qutusuna köçürmür, birdəfəlik silir. Hər silmədən əvvəl təsdiq soruşulur.

## Lisenziya

netio.winSftpClient [Commons Clause şərti ilə Apache License 2.0](LICENSE) lisenziyası ilə yayılır.

- Proqramı pulsuz istifadə edə, köçürə və dəyişdirə bilərsiniz; şirkət daxilində istifadə də buna daxildir.
- Satış hüququ lisenziyaya daxil deyil. Proqramın özünü və ya dəyəri tamamilə və ya əsasən ondan gələn ödənişli məhsul və ya xidməti (ödənişli hostinq və dəstək daxil olmaqla) satmaq üçün müəllifin ayrıca icazəsi lazımdır. Əlaqə: <https://alptekin.sunnetci.net>

Hüquqi qüvvəyə lisenziya mətni malikdir; bu xülasə yalnız rahatlıq üçündür. Proqramın istifadə etdiyi üçüncü tərəf kitabxanaları öz lisenziyalarına tabedir.

---

© 2026 Alptekin Sünnetci · <https://alptekin.sunnetci.net>
