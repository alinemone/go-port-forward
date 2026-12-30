<div dir="rtl">

# ‏pf — مدیریت پورت‌فوروارد

[🇮🇷 فارسی](README.fa.md) • [🇬🇧 English](README.md)

دستورهای `kubectl port-forward` رو یک بار ذخیره کن، بعد همه رو با اسم و توی یک ترمینال اجرا کن. ‏pf وضعیتشون رو زنده نشون می‌ده و اگه قطع بشن دوباره وصلشون می‌کنه. روی ویندوز، لینوکس و مک کار می‌کنه.

**فهرست:** [نصب](#install) · [شروع سریع](#start) · [سرویس‌ها](#services) · [پیدا کردن سرویس](#discover) · [گروه‌ها](#groups) · [صفحه‌ی زنده](#live) · [گواهی](#cert) · [آدرس کلاستر](#alias) · [آزاد کردن پورت](#cleanup) · [ظاهر](#look) · [تکمیل با Tab](#tab) · [آپدیت](#update) · [همه‌ی دستورها](#commands) · [رفع اشکال](#help)

<a id="install"></a>
## ۱. نصب

**ویندوز** (PowerShell، دسترسی ادمین لازم نیست):

```powershell
irm https://raw.githubusercontent.com/alinemone/go-port-forward/main/install.ps1 | iex
```

**لینوکس / مک:**

```bash
curl -fsSL https://raw.githubusercontent.com/alinemone/go-port-forward/main/install.sh | sh
```

یک ترمینال جدید باز کن و با `pf version` نصب رو چک کن. یک kubeconfig با دسترسی به کلاستر هم لازم داری. خود برنامه‌ی kubectl فقط برای `pf k` لازمه.

<details>
<summary>محل نصب، نسخه‌ی مشخص، نصب دستی</summary>

- ویندوز: `~\.pf\pf.exe`. لینوکس و مک: `/usr/local/bin/pf` اگه قابل نوشتن باشه، وگرنه `~/.local/bin/pf`.
- با `PF_VERSION=v3.5.2` یک نسخه‌ی مشخص نصب می‌شه و با `PF_INSTALL_DIR` پوشه‌ی نصب رو انتخاب می‌کنی.
- نصب دستی: فایل سیستمت رو از [Releases](https://github.com/alinemone/go-port-forward/releases) بگیر، با `SHA256SUMS.txt` چکش کن، اسمش رو `pf` بذار (ویندوز: `pf.exe`) و توی PATH قرارش بده. روی لینوکس و مک `chmod +x pf` هم بزن.

</details>

<a id="start"></a>
## ۲. شروع سریع

```bash
pf add db "kubectl -n prod port-forward svc/postgres 15432:5432"
pf db
```

حالا Postgres روی `localhost:15432` در دسترسه. در `15432:5432` پورت سمت چپ روی **سیستم خودته** و سمت راست پورت داخل کلاستره. با `q` خارج می‌شی و همه‌چیز متوقف می‌شه.

<a id="services"></a>
## ۳. سرویس‌ها

هر سرویس یک اسمه به‌علاوه‌ی یک دستور `kubectl port-forward`.

```bash
pf add redis "kubectl -n prod port-forward svc/redis 6379:6379"
pf list                  # لیست سرویس‌ها
pf run db,redis          # اجرای چندتا با هم (کوتاه‌تر: pf db,redis)
pf run all               # اجرای همه
pf rename db database    # گروه‌ها هم به‌روز می‌شن
pf delete redis
pf edit                  # ویرایش کل تنظیمات به شکل JSON
```

- فقط دستور `kubectl port-forward` پشتیبانی می‌شه، نه تونل ssh یا دستورهای دیگه.
- برای کلاستر دیگه، `--context NAME` رو توی دستور بنویس.
- اگه `pf add` رو با اسم تکراری بزنی، سرویس قبلی جایگزین می‌شه.

<a id="discover"></a>
## ۴. پیدا کردن خودکار سرویس‌ها

‏pf دیتابیس‌ها و کش‌های یک namespace رو پیدا می‌کنه و دستورشون رو خودش می‌سازه:

```bash
pf d my-namespace
```

1. **Target:** انتخاب context (با `Ctrl+T`) و namespace.
2. **Select:** انتخاب سرویس‌ها با `Space`. دیتابیس‌ها و کش‌ها اول لیست‌اند.
3. **Review:** اسم و پورت لوکال رو اگه خواستی عوض کن و با `Enter` ذخیره کن.

<a id="groups"></a>
## ۵. گروه‌ها

چند سرویس رو با یک اسم اجرا کن:

```bash
pf group add backend db,redis
pf backend                               # اجرای گروه
pf group add-service backend api
pf group remove-service backend redis
pf group list
pf group rename backend core
pf group delete core                     # خود سرویس‌ها حذف نمی‌شن
```

اسم گروه نباید با اسم یک سرویس یکی باشه.

<a id="live"></a>
## ۶. صفحه‌ی زنده

‏`pf <name>` صفحه‌ی زنده رو باز می‌کنه و `pf` خالی همون صفحه رو بدون سرویس. برای هر سرویس وضعیت، پورت لوکال، مدت اجرا و نمودار ترافیک رو می‌بینی و لاگ‌ها پایین صفحه‌ان.

| کلید | کار |
|------|-----|
| `↑` `↓` | انتخاب سرویس |
| `a` | افزودن، ویرایش یا اجرای سرویس‌ها و گروه‌های ذخیره‌شده |
| `d` | پیدا کردن سرویس‌های یک namespace |
| `r` / `Ctrl+R` | ری‌استارت سرویس انتخاب‌شده / همه |
| `s` | توقف سرویس انتخاب‌شده |
| `i` | نمایش یا مخفی کردن جزئیات (گروه، context، namespace، پورت‌ها) |
| `L` | لاگ همه / فقط سرویس انتخاب‌شده |
| `Ctrl+L` | پاک کردن لاگ‌های روی صفحه |
| `PgUp` `PgDn` | اسکرول لاگ |
| `y` | کپی آدرس کلاستر (وقتی [alias](#alias) روشنه) |
| `c` | ویرایش تنظیمات |
| `?` | همه‌ی کلیدهای صفحه‌ی فعلی |
| `q` / `Ctrl+C` | خروج و توقف همه |

در صفحه‌ی `a`: برای جستجو تایپ کن. `Space` انتخاب، `Enter` اجرا، `Ctrl+N` ساخت، `Ctrl+E` ویرایش، `Ctrl+D` حذف و `Esc` برگشته.

اگه تونل قطع بشه یا pod عوض بشه، pf خودش دوباره وصل می‌شه و دست از تلاش برنمی‌داره.

<a id="cert"></a>
## ۷. گواهی و kubectl

اگه کلاسترت گواهی P12 می‌خواد، یک بار اضافه‌ش کن:

```bash
pf cert add company.p12      # رمز رو می‌پرسه و هیچ‌وقت ذخیره‌ش نمی‌کنه
pf cert list
pf cert remove
```

بعد از اون برای همه‌ی سرویس‌ها استفاده می‌شه، مگر اینکه خود دستور گواهی جدا داشته باشه. برای اجرای بقیه‌ی دستورهای kubectl با همین گواهی از `pf k` استفاده کن (kubectl باید نصب باشه):

```bash
pf k get pods -n prod
```

<a id="alias"></a>
## ۸. آدرس کلاستر روی سیستم خودت (alias)

با این قابلیت، برنامه‌ی لوکالت به‌جای `localhost` از **همون آدرسی که توی کلاستر داره** استفاده می‌کنه. چون فایل hosts سیستم رو تغییر می‌ده، پیش‌فرض خاموشه.

```bash
pf alias on        # روشن کن، بعد pf رو دوباره اجرا کن
pf alias           # وضعیت و آدرس‌های فعال
pf alias off
pf alias clear     # پاک کردن آدرس‌های جامونده از فایل hosts
```

برای `kubectl -n prod port-forward svc/postgres 15432:5432` می‌تونی به این آدرس وصل شی:

```
postgres.prod.svc.cluster.local:15432
```

- **پورت لوکال رو بزن** (`15432`)، نه پورت کلاستر رو. اگه نمی‌خوای تنظیمات برنامه‌ت عوض بشه، دو پورت رو یکی بذار، مثل `5432:5432`.
- **دستور باید `-n` داشته باشه** و هدفش `svc/` یا `deploy/` و مانند اون باشه. برای `pod/` آدرس خودکار ساخته نمی‌شه.
- ‏pf در هر اجرا یک بار دسترسی ادمین (UAC یا sudo) می‌خواد و موقع خروج آدرس‌ها رو پاک می‌کنه. اگه قبول نکنی، `localhost` همچنان کار می‌کنه.
- همه‌ی سرویس‌ها رو توی **یک** pf اجرا کن. دو pf هم‌زمان آدرس‌های همدیگه رو پاک می‌کنن.

### دامنه‌ی کلاسترت `cluster.local` نیست؟

آدرس خودکار همیشه به `.svc.cluster.local` ختم می‌شه. اگه دامنه‌ی کلاسترت فرق داره (مثل `cluster.kaveh`) یا برنامه‌ت اسم سرویس دیگه‌ای رو صدا می‌زنه، `pf edit` رو بزن و آدرس دقیق رو از تنظیمات برنامه‌ت کپی کن و زیر **پورت لوکال** بنویس:

```json
"hostAlias": {
  "enable": true,
  "ports": {
    "15432": ["postgres.prod.svc.cluster.kaveh"]
  }
}
```

‏pf رو دوباره اجرا کن و به `postgres.prod.svc.cluster.kaveh:15432` وصل شو.

### پورت لوکال مشترک، MongoDB و Kafka

- **پورت مشترک:** وقتی alias روشنه، چند سرویس می‌تونن یک پورت لوکال داشته باشن. هر کدوم IP لوکال جدا می‌گیره، پس با آدرس کلاستر وصل شو، نه `localhost`. اگه آدرسشون هم یکیه (سرویس و namespace هم‌نام در دو کلاستر)، پورت لوکال متفاوت بذار.
- **MongoDB replica set و Kafka:** کلاینت اینا به هر pod با اسم خودش وصل می‌شه. وقتی alias روشنه، pf خودش برای همه‌ی podها تونل باز می‌کنه.

<a id="cleanup"></a>
## ۹. آزاد کردن پورت

```bash
pf cleanup          # آزاد کردن پورت‌های لوکال سرویس‌های ذخیره‌شده
pf cleanup --all    # بستن همه‌ی پروسه‌های kubectl و ssh (اول می‌پرسه)
```

> ⚠️ ‏`pf cleanup` **هر برنامه‌ای** رو که اون پورت‌ها رو گرفته می‌بنده، مثلاً Postgres لوکال روی 5432. ‏pf هیچ‌وقت خودش سرخود این کار رو نمی‌کنه.

<a id="look"></a>
## ۱۰. ظاهر

```bash
pf theme            # لیست تم‌ها
pf theme ocean      # default، ocean، sunset
pf icon on          # آیکون سرویس‌ها؛ ترمینالت باید Nerd Font داشته باشه
```

<details>
<summary>تم و آیکون دلخواه</summary>

‏`pf edit` رو بزن و این رو اضافه کن:

```json
"themes": {
  "mine": { "accent": "#D32F2F", "heading": "#F5F5F5" }
},
"icon": {
  "enable": true,
  "ports": { "5432": { "color": "#4FC3F7" } }
}
```

بعد `pf theme mine` رو بزن. رنگ‌های تم: `text`، `muted`، `border`، `accent`، `accentAlt`، `warn`، `error`، `heading`، `selected`. هر کدوم رو ننویسی از `default` میاد.

آیکون از روی پورت سمت کلاستر انتخاب می‌شه. برای هر کدوم می‌تونی `glyph` (از [لیست Nerd Font](https://www.nerdfonts.com/cheat-sheet)) و `color` بذاری. ‏`icon.group` همین کار رو برای گروه‌ها می‌کنه.

</details>

<a id="tab"></a>
## ۱۱. تکمیل با Tab

```bash
pf completion install
```

ترمینال جدید باز کن. حالا Tab دستورها، سرویس‌ها و گروه‌ها رو کامل می‌کنه. روی bash، zsh، fish و PowerShell کار می‌کنه، ولی نه روی cmd.exe. اگه شل رو اشتباه تشخیص داد، اسمش رو بنویس: `pf completion install zsh`.

<a id="update"></a>
## ۱۲. آپدیت

```bash
pf update
```

<a id="commands"></a>
## همه‌ی دستورها

| دستور | کوتاه | کار |
|-------|-------|-----|
| `pf <name>` | | اجرای سرویس یا گروه |
| `add` | `a` | ذخیره‌ی سرویس |
| `discover` | `d` | پیدا کردن سرویس‌های یک namespace |
| `list` | `l` | لیست سرویس‌ها |
| `run` | `r` | اجرای سرویس‌ها یا گروه‌ها (`ra` همه رو اجرا می‌کنه) |
| `rename` | `mv` | تغییر نام سرویس یا گروه |
| `delete` | `rm` | حذف سرویس |
| `edit` | | ویرایش تنظیمات |
| `group` | `g` | مدیریت گروه‌ها |
| `cert` | | مدیریت گواهی |
| `kubectl` | `k` | اجرای kubectl با گواهی |
| `alias` | | آدرس کلاستر روی سیستم خودت |
| `cleanup` | `c` | آزاد کردن پورت |
| `theme` / `icon` | | ظاهر |
| `completion` | | تکمیل با Tab |
| `update` | `u` | آپدیت pf |
| `version` | `v` | نمایش نسخه |
| `help` | `h` | راهنما |

<a id="help"></a>
## رفع اشکال

| مشکل | راه‌حل |
|------|--------|
| پورت اشغاله | پورت لوکال رو عوض کن یا `pf cleanup` رو بزن |
| سرویس بالا نمیاد | لاگش رو توی صفحه‌ی زنده بخون، بعد context، namespace و دسترسی‌ات رو چک کن |
| خطای گواهی | `pf cert list` رو ببین و فایل رو دوباره اضافه کن |
| ‏alias وصل نمی‌شه | پورت لوکال رو بزن و وقتی pf در حال اجراست آدرس رو با `pf alias` چک کن |
| هشدار آنتی‌ویروس | ‏pf پورت لوکال باز می‌کنه و ممکنه هشدار اشتباه بگیری. فایل رو با `SHA256SUMS.txt` مقایسه کن |

## فایل‌ها

همه‌چیز توی `~/.pf/` است: `services.json` سرویس‌ها، گروه‌ها و تنظیمات رو داره و `certs/` گواهی و کلید خصوصی استخراج‌شده رو. پوشه‌ی `certs/` رو با کسی به اشتراک نذار.

## ساخت از سورس

‏Go نسخه‌ی 1.26 به بالا لازمه:

```bash
go build -trimpath -o pf ./cmd/pf      # ویندوز: -o pf.exe
go test ./...
```

گزارش باگ و Pull Request خوش‌آمده.

</div>
