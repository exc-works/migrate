# कॉन्फ़िगरेशन

प्रोजेक्ट डायरेक्टरी में `migration_config.yml` बनाएँ और संपादित करें:

```sh
migrate new config
```

## डेटाबेस कनेक्शन

`DATABASE_DSN` वेरिएबल से PostgreSQL कनेक्शन:

```yaml
# डेटाबेस प्रकार
dialect: postgres
# चलाने से पहले DATABASE_DSN सेट करें
data_source_name: "${DATABASE_DSN}"
# माइग्रेशन फ़ाइलों की डायरेक्टरी
migration_source: migrations
# लागू संस्करणों की तालिका
schema_name: migration_schema
```

| फ़ील्ड | उपयोग | डिफ़ॉल्ट |
| --- | --- | --- |
| `dialect` | डेटाबेस प्रकार | `postgres` |
| `data_source_name` | एक कनेक्शन; `data_sources` के साथ नहीं | एकल मोड में आवश्यक |
| `data_sources` | नाम वाले कनेक्शन | निष्क्रिय |
| `migration_source` | फ़ाइल डायरेक्टरी | `migrations` |
| `schema_name` | इतिहास तालिका | `migration_schema` |
| `working_directory` | फ़ाइल खोज का आधार | वर्तमान डायरेक्टरी |
| `migrate_out_of_order` | पुराने लंबित संस्करण चलाएँ | `false` |
| `logger_level` | `debug`, `info`, `warn`, `error` | `info` |

### कनेक्शन उदाहरण

होस्ट, पोर्ट, डेटाबेस या Oracle सर्विस बदलें और `DB_USER`, `DB_PASSWORD` सेट करें। SQLite में फ़ाइल पथ दें।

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

URL में उपयोगकर्ता/पासवर्ड के `@`, `:`, `/` जैसे अक्षर URL-encode करें। वेरिएबल प्रतिस्थापन यह अपने-आप नहीं करता। MySQL/MariaDB/TiDB का `user:password@tcp(...)` URL encoding नहीं उपयोग करता। TLS/SSL सर्वर की आवश्यकता के अनुसार रखें।

### लॉग स्तर {#logging}

| मान | संदेश |
| --- | --- |
| `debug` | डिबग, सूचना, चेतावनी, त्रुटि |
| `info` | सूचना, चेतावनी, त्रुटि |
| `warn` | चेतावनी और त्रुटि; `warning` भी मान्य |
| `error` | केवल त्रुटि |

```yaml
logger_level: debug # समस्या जाँच में डिबग संदेश दिखाएँ
```

## एनवायरनमेंट वेरिएबल {#environment-variables}

`${DATABASE_DSN}` का सेट होना आवश्यक है। `${DB_NAME:app}` अनुपस्थित होने पर `app` लेता है। एक YAML कई परिवेशों में उपयोग करें और क्रेडेंशियल वेरिएबल या सीक्रेट स्टोर से दें। SSH होस्ट/उपयोगकर्ता और प्रॉक्सी पता भी टेम्पलेट स्वीकार करते हैं।

## फ़ाइल खोज क्रम {#configuration-file-search-order}

कार्य डायरेक्टरी में पहली उपलब्ध फ़ाइल उपयोग होती है:

1. `migration_config.yml`
2. `migration_config.yaml`
3. `migration_config.json`

फ़ाइलें मिलाई नहीं जातीं। मिली फ़ाइल गलत या अपठनीय हो तो त्रुटि होगी। `-c` केवल चुनी फ़ाइल पढ़ता है, उसके न होने पर दूसरा विकल्प नहीं खोजता।

```sh
migrate -c ./configs/dev.yml status
```

## परिस्थिति के अनुसार बनाएँ

| परिस्थिति | कमांड |
| --- | --- |
| एक डेटाबेस | `migrate new config` |
| अपना नाम | `migrate new config dev.yml` |
| कई डेटाबेस | `migrate new config --multi` |
| चार डेटाबेस | `migrate new config --multi --shards 4` |
| SSH Agent | `migrate new config --ssh-tunnel` |
| निजी कुंजी | `migrate new config --ssh-tunnel --ssh-auth private_key` |
| SSH पासवर्ड | `migrate new config --ssh-tunnel --ssh-auth password` |
| SOCKS5 | `migrate new config --ssh-tunnel --proxy socks5` |
| HTTP CONNECT | `migrate new config --ssh-tunnel --proxy http` |

विकल्प जोड़ सकते हैं। ओवरराइट के लिए `--force`, सभी विकल्पों के लिए `migrate new config --help` देखें।

```sh
migrate new config shards.yml --multi --shards 4 --ssh-tunnel --proxy socks5
```

## कई डेटाबेस {#multiple-databases}

`data_source_name` की जगह `data_sources` दें। प्रकार, फ़ाइलें और इतिहास तालिका नाम साझा हैं। बनाए नाम `shard_0` और वेरिएबल `SHARD_0_DSN` से शुरू होते हैं।

```yaml
dialect: postgres
migration_source: migrations
schema_name: migration_schema
data_sources:
  shard_0:
    data_source_name: "${SHARD_0_DSN}" # पहले डेटाबेस का कनेक्शन
  shard_1:
    data_source_name: "${SHARD_1_DSN}" # दूसरे डेटाबेस का कनेक्शन
```

![माइग्रेशन फ़ाइलें → shard_0 / shard_1 → परिणाम](../assets/diagrams/multiple-databases-hi.svg)

```sh
migrate create
migrate up --dry-run
migrate up
migrate status
```

हर डेटाबेस अपने इतिहास से लंबित संस्करण चुनकर क्रम में चलाता है। सफल संस्करण दोबारा नहीं चलते। `new version` एक साझा फ़ाइल बनाता है। डिफ़ॉल्ट समानांतर सीमा 8 है; `--parallel 1` क्रमिक है।

```sh
migrate up --parallel 4
migrate status --output json
```

एक विफलता दूसरों को नहीं रोकती। नाम के अनुसार परिणाम मिलते हैं; कोई विफलता हो तो निकास कोड गैर-शून्य है। यह डेटाबेसों के बीच ट्रांज़ैक्शन नहीं है: दूसरे सफल बदलाव वापस नहीं होते। Ctrl+C नए काम रोकता और सक्रिय काम रद्द करता है।

ऊपरी `ssh_tunnel` साझा है। स्थानीय SSH ऑब्जेक्ट उसे पूरा बदलता है; अनुपस्थित या `null` हो तो साझा मान मिलता है। [SSH](./ssh-tunnels) देखें। हर असली DB एक बार सेट करें, समान DB पर टकराते कमांड न चलाएँ, रन में फ़ाइल/निर्भरता न बदलें। विफलता के बाद डेटा और इतिहास जाँचकर दोहराएँ।

## लाइफ़साइकल हुक कॉन्फ़िगर करें {#lifecycle-hooks}

लाइफ़साइकल हुक `migrate up` या `migrate down` में चुने हुए समय पर कोई काम चलाता है। इसका उपयोग तैयारी करने, कमिट से पहले डेटा जाँचने या परिणाम बताने के लिए करें।

`migrate new config` के YAML में सभी 12 चरणों के उदाहरण टिप्पणियों के रूप में हैं। संपादन योग्य JSON उदाहरण के लिए `migrate new config --format json --hook-examples` चलाएँ। ज़रूरी चरण रखें और माइग्रेशन से पहले उनकी फ़ाइलें तैयार करें।

### हर हुक कब चलता है

| कॉन्फ़िगरेशन कुंजी | चलने का समय |
| --- | --- |
| `before_up` | योजना तैयार होने के बाद और पहले माइग्रेशन से पहले, जैसे बैकअप के लिए। |
| `before_each_up` | ट्रांज़ैक्शन या कनेक्शन तैयार होने पर, हर माइग्रेशन लागू करने से पहले। |
| `after_each_up` | माइग्रेशन सफल होने के बाद और हिस्ट्री लिखने तथा चरण कमिट करने से पहले। |
| `after_each_up_error` | माइग्रेशन, `after_each_up`, हिस्ट्री लिखने या कमिट के विफल या रद्द होने पर सफ़ाई के बाद। |
| `after_up` | सभी माइग्रेशन कमिट होने के बाद, जैसे ऑडिट या सफलता की सूचना के लिए। |
| `after_up_error` | `before_up` सफल होने के बाद कोई चरण विफल या रद्द होने पर। इसमें `before_each_up` की विफलता शामिल है। |
| `before_down` | रोलबैक की योजना तैयार होने के बाद और पहले रोलबैक से पहले, जैसे बैकअप के लिए। |
| `before_each_down` | ट्रांज़ैक्शन या कनेक्शन तैयार होने पर, हर माइग्रेशन को रोलबैक करने से पहले। |
| `after_each_down` | रोलबैक सफल होने के बाद और हिस्ट्री हटाने तथा चरण कमिट करने से पहले। |
| `after_each_down_error` | रोलबैक, `after_each_down`, हिस्ट्री हटाने या कमिट के विफल या रद्द होने पर सफ़ाई के बाद। |
| `after_down` | सभी रोलबैक कमिट होने के बाद, जैसे ऑडिट या सफलता की सूचना के लिए। |
| `after_down_error` | `before_down` सफल होने के बाद कोई रोलबैक चरण विफल या रद्द होने पर। इसमें `before_each_down` की विफलता शामिल है। |

एक ही चरण के हुक कॉन्फ़िगरेशन में दिए गए क्रम में चलते हैं।

खाली योजना में कोई हुक नहीं चलता। `before_up` या `before_down` विफल होने पर पहला चरण शुरू होने से पहले रन रुक जाता है।

हर उदाहरण में `migrations/` में लंबित माइग्रेशन वाला SQLite प्रोजेक्ट है। एक समय में एक कॉन्फ़िगरेशन इस्तेमाल करें। उदाहरण मिलाने के लिए चरणों को एक `hooks` सेक्शन में रखें।

### SQL से सफल रन दर्ज करें

कॉन्फ़िगरेशन फ़ाइल के सापेक्ष SQL को `hooks/audit-up.sql` में सेव करें। सफल `up` के बाद `after_up` ऑडिट रिकॉर्ड लिखता है। हर SQL स्टेटमेंट सेमीकोलन पर समाप्त करें।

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

### स्क्रिप्ट से भरे गए डेटा की जाँच करें

`V2__backfill_email.sql` को सभी उपयोगकर्ताओं का `users.email` भरना है। स्क्रिप्ट `hooks/verify-email-backfill.js` में सेव करें। एक्सपोर्ट किया गया सिंक्रोनस फ़ंक्शन `run(db, event)` वर्शन देखता है और ईमेल न होने पर त्रुटि फेंकता है। ट्रांज़ैक्शन वाला चरण रोलबैक होगा। `script` में JS, TS और MJS का उपयोग कर सकते हैं। `event` केवल पढ़ने के लिए है।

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

### कमांड से माइग्रेशन की विफलता बताएँ

शेल स्क्रिप्ट को `hooks/notify.sh` में सेव करें। `command` ऐरे `hooks` डायरेक्टरी में `sh` शुरू करता है। प्रोसेस एनवायरनमेंट लेता है और उसे `MIGRATE_VERSION` तथा `MIGRATE_ERROR` मिलते हैं। अलर्ट भेजने के लिए `printf` की जगह टीम की नोटिफ़िकेशन कमांड रखें।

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

### उदाहरणों का पूर्वावलोकन करें और चलाएँ

```sh
migrate create
migrate up --dry-run
migrate up
```

`--dry-run` सफल निष्पादन में चलने वाले हुक दिखाता है। पूर्वावलोकन में हुक नहीं चलते। `data_sources` के साथ प्रत्येक डेटाबेस अपने हुक स्वतंत्र रूप से चलाता है।

SQL और स्क्रिप्ट के सापेक्ष पथ और `working_dir` कॉन्फ़िगरेशन फ़ाइल की डायरेक्टरी से तय होते हैं। हर हुक के लिए एक निष्पादन विधि चुनें। किसी हुक की समय सीमा `timeout` से दें, जैसे `5s`। `error_hook_timeout` हर त्रुटि चरण की समय सीमा है और उसका डिफ़ॉल्ट `30s` है।

ट्रांज़ैक्शन वाले चरण के पहले या बाद चलने वाले SQL और स्क्रिप्ट हुक उसी ट्रांज़ैक्शन का उपयोग करते हैं। त्रुटि हुक सफ़ाई के बाद चलते हैं। डेटाबेस से जुड़ने वाली बाहरी कमांड अलग सेशन खोलती है। पूरे रन के अंत में `after_up` या `after_down` विफल होने तक माइग्रेशन चरण कमिट हो चुके होते हैं।

Go में `migrate.Config.Hooks` से कॉलबैक रजिस्टर करें और `migrate.HookEvent.DB` से डेटाबेस का उपयोग करें।

## कार्य डायरेक्टरी

```sh
migrate -w ./deploy up
migrate -w ./deploy -c configs/dev.yml status
```

`-w` खोज निर्धारित कर `working_directory` बदलता है। सापेक्ष `migration_source` वहीं से है; केवल `-c` आधार नहीं बदलता। सापेक्ष SSH पथ कॉन्फ़िगरेशन फ़ाइल से शुरू होते हैं।

## दूरस्थ माइग्रेशन स्रोत {#remote-migration-directories}

`migration_source` में किसी निश्चित कमिट की GitHub डायरेक्टरी या रिलीज़ के लिए अलग S3 प्रीफ़िक्स दें। डिफ़ॉल्ट रूप से CLI GitHub API से ZIP डाउनलोड करता है। `github.transport: ssh` से CLI चलाने वाले खाते की OpenSSH सेटिंग इस्तेमाल होती है। S3 के लिए AWS SDK की क्रेडेंशियल चेन इस्तेमाल होती है। सभी लक्ष्य डाउनलोड की गई फ़ाइलें साझा करते हैं और हर डेटाबेस अपना प्लान और हुक चलाता है।

```yaml
migration_source: "github://acme/payments/db/migrations#v1.8.0"
# migration_source: "s3://acme-releases/payments/v1.8.0/migrations/"
```
