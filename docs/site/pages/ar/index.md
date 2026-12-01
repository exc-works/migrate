---
layout: home
hero:
  name: migrate
  text: "إدارة تغييرات قواعد البيانات."
  tagline: "ترحيلات مرتبة لقاعدة بيانات واحدة أو لعدة قواعد."
  actions:
    - theme: brand
      text: "ابدأ الآن"
      link: ./quick-start
    - theme: alt
      text: "اقرأ الوثائق"
      link: ./guide
features:
  - title: "اختيار مصدر الترحيلات"
    details: "اقرأ الملفات مرة واحدة من مجلد محلي أو إصدار على GitHub أو بادئة في S3. تطبّق كل قاعدة بيانات الإصدارات المعلّقة لديها."
    link: "./configuration#remote-migration-directories"
    linkText: "إعداد المصدر"
  - title: "إجراءات دورة حياة الترحيل"
    details: "تحقّق من البيانات قبل تثبيت المعاملة، أو سجّل نجاح النشر، أو أرسل إشعارًا عند الفشل."
    link: "./configuration#lifecycle-hooks"
    linkText: "إعداد الإجراءات"
  - title: "قواعد متعددة وأداة واحدة"
    details: "دعم PostgreSQL وMySQL وMariaDB وSQLite وOracle وSQL Server وClickHouse وTiDB وRedshift."
    link: "./databases"
    linkText: "عرض الدعم"
  - title: "ترحيلات SQL والسكربتات"
    details: "اكتب الترحيلات بملفات SQL أو TS أو JS أو MJS."
    link: "./scripting"
    linkText: "كتابة سكربت"
  - title: "تحديث عدة قواعد"
    details: "شارك الملفات وشغّلها بالتوازي مع سجل ونتائج مستقلة لكل قاعدة."
    link: "./configuration#multiple-databases"
    linkText: "إعداد عدة قواعد"
  - title: "متغيرات البيئة"
    details: "احفظ إعدادات المشروع في YAML واختر الاتصالات حسب البيئة عبر المتغيرات."
    link: "./configuration#environment-variables"
    linkText: "إعداد الاتصالات"
  - title: "أنفاق SSH والوكلاء"
    details: "اتصل عبر خادم وسيط بكلمة مرور أو مفتاح خاص أو SSH Agent، مع وكيل SOCKS5 أو HTTP CONNECT اختياري."
    link: "./ssh-tunnels"
    linkText: "الاتصال البعيد"
  - title: "معاينة وتحقق وتراجع"
    details: "راجع الخطة واكتشف تعديل الملفات المطبقة وتراجع عن الإصدارات باستخدام Down."
    link: "./applying"
    linkText: "تطبيق التغييرات"
---
