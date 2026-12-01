# الإعدادات

أنشئ `migration_config.yml` وعدّله داخل مجلد المشروع:

```sh
migrate new config
```

## الاتصال بقاعدة البيانات

مثال PostgreSQL يقرأ الاتصال من `DATABASE_DSN`:

```yaml
# نوع قاعدة البيانات
dialect: postgres
# اضبط DATABASE_DSN قبل التشغيل
data_source_name: "${DATABASE_DSN}"
# مجلد ملفات الترحيل
migration_source: migrations
# جدول الإصدارات المطبقة
schema_name: migration_schema
```

| الحقل | الغرض | الافتراضي |
| --- | --- | --- |
| `dialect` | نوع قاعدة البيانات | `postgres` |
| `data_source_name` | اتصال واحد؛ لا يجتمع مع `data_sources` | مطلوب لقاعدة واحدة |
| `data_sources` | اتصالات مسماة | غير مفعّل |
| `migration_source` | مجلد الملفات | `migrations` |
| `schema_name` | جدول السجل | `migration_schema` |
| `working_directory` | أساس البحث عن الملفات | المجلد الحالي |
| `migrate_out_of_order` | تطبيق الإصدارات المعلقة الأقدم | `false` |
| `logger_level` | `debug` أو `info` أو `warn` أو `error` | `info` |

### أمثلة الاتصال

غيّر المضيف والمنفذ واسم القاعدة أو خدمة Oracle واضبط `DB_USER` و`DB_PASSWORD`. يستخدم SQLite مسار ملف.

::: code-group

```yaml [PostgreSQL]
dialect: postgres
data_source_name: "postgres://${DB_USER}:${DB_PASSWORD}@db.example:5432/app?sslmode=require"
```

```yaml [MySQL]
dialect: mysql
data_source_name: "${DB_USER}:${DB_PASSWORD}@tcp(db.example:3306)/app?parseTime=true"
```

```yaml [MariaDB]
dialect: mariadb
data_source_name: "${DB_USER}:${DB_PASSWORD}@tcp(db.example:3306)/app?parseTime=true"
```

```yaml [SQLite]
dialect: sqlite
data_source_name: "./demo.sqlite"
```

```yaml [Oracle]
dialect: oracle
data_source_name: "oracle://${DB_USER}:${DB_PASSWORD}@db.example:1521/FREEPDB1"
```

```yaml [SQL Server]
dialect: mssql
data_source_name: "sqlserver://${DB_USER}:${DB_PASSWORD}@db.example:1433?database=app"
```

```yaml [ClickHouse]
dialect: clickhouse
data_source_name: "clickhouse://${DB_USER}:${DB_PASSWORD}@db.example:9000/app"
```

```yaml [TiDB]
dialect: tidb
data_source_name: "${DB_USER}:${DB_PASSWORD}@tcp(db.example:4000)/app?parseTime=true"
```

```yaml [Redshift]
dialect: redshift
data_source_name: "postgres://${DB_USER}:${DB_PASSWORD}@cluster.example:5439/app?sslmode=require"
```

:::

في روابط URL، رمّز المحارف الخاصة في المستخدم وكلمة المرور مثل `@` و`:` و`/`. استبدال المتغيرات لا يرمّزها تلقائيًا. صيغة MySQL/MariaDB/TiDB ‏`user:password@tcp(...)` لا تستخدم ترميز URL. اضبط TLS/SSL حسب متطلبات الخادم.

### مستويات السجل {#logging}

| القيمة | الرسائل |
| --- | --- |
| `debug` | تنقيح ومعلومات وتحذيرات وأخطاء |
| `info` | معلومات وتحذيرات وأخطاء |
| `warn` | تحذيرات وأخطاء؛ يقبل `warning` أيضًا |
| `error` | أخطاء فقط |

```yaml
logger_level: debug # إظهار رسائل التنقيح
```

## متغيرات البيئة {#environment-variables}

يتطلب `${DATABASE_DSN}` متغيرًا مضبوطًا، بينما يستخدم `${DB_NAME:app}` القيمة `app` عند غيابه. شارك YAML بين البيئات وقدّم الأسرار عبر متغيرات أو مخزن أسرار. مضيف SSH والمستخدم وعنوان الوكيل يقبلون المتغيرات أيضًا.

## ترتيب البحث {#configuration-file-search-order}

يُستخدم أول ملف موجود في مجلد العمل:

1. `migration_config.yml`
2. `migration_config.yaml`
3. `migration_config.json`

لا تُدمج الملفات. الملف المختار غير الصالح أو غير المقروء يسبب خطأ. مع `-c` يُستخدم الملف المحدد فقط، حتى إن كان مفقودًا.

```sh
migrate -c ./configs/dev.yml status
```

## إنشاء إعدادات حسب الحالة

| الحالة | الأمر |
| --- | --- |
| قاعدة واحدة | `migrate new config` |
| اسم مخصص | `migrate new config dev.yml` |
| عدة قواعد | `migrate new config --multi` |
| أربع قواعد | `migrate new config --multi --shards 4` |
| SSH Agent | `migrate new config --ssh-tunnel` |
| مفتاح خاص | `migrate new config --ssh-tunnel --ssh-auth private_key` |
| كلمة مرور SSH | `migrate new config --ssh-tunnel --ssh-auth password` |
| SOCKS5 | `migrate new config --ssh-tunnel --proxy socks5` |
| HTTP CONNECT | `migrate new config --ssh-tunnel --proxy http` |

يمكن جمع الخيارات. استخدم `--force` للكتابة فوق ملف، و`migrate new config --help` لجميع الخيارات.

```sh
migrate new config shards.yml --multi --shards 4 --ssh-tunnel --proxy socks5
```

## عدة قواعد بيانات {#multiple-databases}

استخدم `data_sources` بدل `data_source_name`. النوع والملفات واسم جدول السجل مشتركة. تبدأ الأسماء المولدة من `shard_0` والمتغيرات من `SHARD_0_DSN`.

```yaml
dialect: postgres
migration_source: migrations
schema_name: migration_schema
data_sources:
  shard_0:
    data_source_name: "${SHARD_0_DSN}" # اتصال قاعدة البيانات الأولى
  shard_1:
    data_source_name: "${SHARD_1_DSN}" # اتصال قاعدة البيانات الثانية
```

![ملفات الترحيل → shard_0 / shard_1 → النتائج](../assets/diagrams/multiple-databases-ar.svg)

```sh
migrate create
migrate up --dry-run
migrate up
migrate status
```

تختار كل قاعدة الإصدارات المعلقة بحسب سجلها وتنفذها بالترتيب دون تكرار الناجح. ينشئ `new version` ملفًا مشتركًا واحدًا. التوازي الافتراضي 8؛ يستخدم `--parallel 1` التنفيذ المتسلسل.

```sh
migrate up --parallel 4
migrate status --output json
```

فشل قاعدة لا يوقف البقية. تُجمع النتائج بالاسم وأي فشل يعيد رمز خروج غير صفري. ليست معاملة بين القواعد؛ لا تُلغى نجاحات القواعد الأخرى. يوقف Ctrl+C المهام الجديدة ويلغي النشطة.

يمكن مشاركة `ssh_tunnel` في المستوى الأعلى. كائن محلي يستبدله كاملًا، أما غيابه أو `null` فيرثه. انظر [SSH](./ssh-tunnels). لا تسجل القاعدة الفعلية مرتين ولا تشغّل عليها أوامر متداخلة. ثبّت الملفات والتبعيات أثناء التشغيل وافحص البيانات والسجل قبل إعادة المحاولة.

## إعداد إجراءات دورة حياة الترحيل {#lifecycle-hooks}

ينفّذ إجراء دورة الحياة مهمة في وقت محدد من `migrate up` أو `migrate down`. استخدمه للاستعداد للتشغيل أو التحقق من البيانات قبل تثبيتها أو الإبلاغ عن النتيجة.

يُنشئ `migrate new config` قالب YAML بأمثلة معلّقة لكل المراحل الاثنتي عشرة. استخدم `migrate new config --format json --hook-examples` لإنشاء مثال JSON قابل للتعديل. أبقِ المراحل المطلوبة وجهّز ملفاتها قبل تشغيل الترحيل.

### متى يُنفَّذ كل إجراء

| مفتاح الإعداد | وقت التنفيذ |
| --- | --- |
| `before_up` | بعد إعداد الخطة وقبل أول ترحيل، مثلاً لإنشاء نسخة احتياطية. |
| `before_each_up` | قبل تطبيق كل ترحيل، بعد تجهيز معاملته أو اتصاله. |
| `after_each_up` | بعد نجاح الترحيل وقبل كتابة سجله وتثبيت الخطوة. |
| `after_each_up_error` | بعد التنظيف إذا فشل الترحيل أو `after_each_up` أو تسجيل التاريخ أو التثبيت، أو أُلغي. |
| `after_up` | بعد تثبيت جميع الترحيلات، مثلاً للتدقيق أو إشعار النجاح. |
| `after_up_error` | عند فشل خطوة تطبيق أو إلغائها بعد نجاح `before_up`، ويشمل ذلك فشل `before_each_up`. |
| `before_down` | بعد إعداد خطة التراجع وقبل أول تراجع، مثلاً لإنشاء نسخة احتياطية. |
| `before_each_down` | قبل التراجع عن كل ترحيل، بعد تجهيز معاملته أو اتصاله. |
| `after_each_down` | بعد نجاح التراجع وقبل حذف سجل التاريخ وتثبيت الخطوة. |
| `after_each_down_error` | بعد التنظيف إذا فشل التراجع أو `after_each_down` أو حذف السجل أو التثبيت، أو أُلغي. |
| `after_down` | بعد تثبيت جميع خطوات التراجع، مثلاً للتدقيق أو إشعار النجاح. |
| `after_down_error` | عند فشل خطوة تراجع أو إلغائها بعد نجاح `before_down`، ويشمل ذلك فشل `before_each_down`. |

تُنفّذ إجراءات المرحلة الواحدة حسب ترتيبها في الإعدادات.

لا تُنفّذ الخطة الفارغة أي إجراء. يؤدي فشل `before_up` أو `before_down` إلى إيقاف التشغيل قبل الخطوة الأولى.

يستخدم كل مثال مشروع SQLite بترحيلات معلقة في `migrations/`. استخدم إعداداً واحداً كل مرة. لدمج الأمثلة، اجمع المراحل في قسم `hooks` واحد.

### تسجيل تشغيل ناجح باستخدام SQL

احفظ SQL في `hooks/audit-up.sql` نسبةً إلى ملف الإعدادات. يكتب `after_up` سجل التدقيق بعد نجاح `up`. أنهِ كل عبارة SQL بفاصلة منقوطة.

```yaml
dialect: sqlite
data_source_name: ./app.sqlite
migration_source: migrations
hooks:
  after_up:
    - name: record apply audit
      sql: hooks/audit-up.sql
      timeout: 5s
```

```sql
CREATE TABLE IF NOT EXISTS migration_audit (
  run_kind TEXT NOT NULL,
  recorded_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO migration_audit (run_kind) VALUES ('up');
```

### التحقق من ملء البيانات ببرنامج نصي

يفترض أن `V2__backfill_email.sql` يملأ `users.email` لكل المستخدمين. احفظ البرنامج في `hooks/verify-email-backfill.js`. تقرأ الدالة المتزامنة المصدّرة `run(db, event)` الإصدار وتطلق خطأً عند وجود عناوين مفقودة. تُلغى تغييرات الخطوة إذا كانت ضمن معاملة. يدعم `script` ملفات JS وTS وMJS. الكائن `event` للقراءة فقط.

```yaml
dialect: sqlite
data_source_name: ./app.sqlite
migration_source: migrations
hooks:
  after_each_up:
    - name: verify email backfill
      script: hooks/verify-email-backfill.js
      timeout: 5s
```

```js
export function run(db, event) {
  if (event.version !== "2") return;

  const missing = db.query("SELECT id FROM users WHERE email IS NULL LIMIT 1");
  if (missing.length > 0) {
    throw new Error("email backfill left NULL values");
  }
}
```

### الإبلاغ عن فشل الترحيل بأمر

احفظ البرنامج في `hooks/notify.sh`. تبدأ مصفوفة `command` تشغيل `sh` في مجلد `hooks`. ترث العملية البيئة وتتلقى `MIGRATE_VERSION` و`MIGRATE_ERROR`. استبدل `printf` بأمر الإشعارات لدى فريقك لإرسال تنبيه.

```yaml
dialect: sqlite
data_source_name: ./app.sqlite
migration_source: migrations
error_hook_timeout: 30s
hooks:
  after_up_error:
    - name: report failure
      command: ["sh", "notify.sh"]
      working_dir: hooks
      timeout: 10s
```

```sh
#!/bin/sh
printf 'Migration %s failed: %s\n' "${MIGRATE_VERSION:-unknown}" "$MIGRATE_ERROR" >&2
```

### معاينة الأمثلة وتشغيلها

```sh
migrate create
migrate up --dry-run
migrate up
```

يعرض `--dry-run` الإجراءات على مسار النجاح دون تشغيلها. عند استخدام `data_sources`، تنفّذ كل قاعدة بيانات إجراءاتها بصورة مستقلة.

يبدأ حل المسارات النسبية لملفات SQL والبرامج النصية و`working_dir` من مجلد ملف الإعدادات. اختر طريقة تنفيذ واحدة لكل إجراء. يحدد `timeout`، مثل `5s`، مهلة إجراء واحد. يحدد `error_hook_timeout` مهلة كل مرحلة أخطاء، وقيمته الافتراضية `30s`.

تشارك إجراءات SQL والبرامج النصية قبل الخطوة أو بعدها في معاملتها إذا كانت تستخدم معاملة. تُنفّذ إجراءات الخطأ بعد التنظيف. يفتح الأمر الخارجي جلسة مستقلة إن اتصل بقاعدة البيانات. إذا فشل `after_up` أو `after_down` في نهاية التشغيل، تكون خطوات الترحيل قد ثُبّتت بالفعل.

في Go، سجّل دوال الاستدعاء في `migrate.Config.Hooks` واستخدم `migrate.HookEvent.DB` للوصول إلى قاعدة البيانات.

## مجلد العمل

```sh
migrate -w ./deploy up
migrate -w ./deploy -c configs/dev.yml status
```

يحدد `-w` البحث ويستبدل `working_directory`. المسار النسبي `migration_source` يبدأ منه؛ `-c` وحده لا يغيره. مسارات ملفات SSH النسبية تبدأ من مجلد ملف الإعدادات.

## مصادر الترحيل البعيدة {#remote-migration-directories}

حدّد في `migration_source` مجلدًا في GitHub عند التزام معيّن، أو بادئة في S3 مخصّصة لإصدار واحد. تُنزّل الأداة أرشيف ZIP عبر واجهة GitHub افتراضيًا. استخدم `github.transport: ssh` للاستفادة من إعدادات OpenSSH لحساب التشغيل. يعتمد S3 على سلسلة بيانات الاعتماد في AWS SDK. تتشارك قواعد البيانات الملفات المنزّلة وتنفّذ كل قاعدة خطة الترحيل والإجراءات الخاصة بها.

```yaml
migration_source: "github://acme/payments/db/migrations#v1.8.0"
# migration_source: "s3://acme-releases/payments/v1.8.0/migrations/"
```
