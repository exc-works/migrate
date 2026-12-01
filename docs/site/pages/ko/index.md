---
layout: home
hero:
  name: migrate
  text: "데이터베이스 변경을 관리하세요."
  tagline: "하나의 데이터베이스부터 여러 데이터베이스까지, 변경을 순서대로 관리합니다."
  actions:
    - theme: brand
      text: "시작하기"
      link: ./quick-start
    - theme: alt
      text: "문서 보기"
      link: ./guide
features:
  - title: "마이그레이션 소스 선택"
    details: "로컬 디렉터리, GitHub 릴리스 또는 S3 접두사에서 파일을 한 번 읽고 각 데이터베이스에 필요한 버전을 적용합니다."
    link: "./configuration#remote-migration-directories"
    linkText: "소스 설정"
  - title: "수명 주기 훅"
    details: "커밋 전에 데이터를 검증하고, 실행이 끝나면 감사 기록을 남기거나 실패를 알릴 수 있습니다."
    link: "./configuration#lifecycle-hooks"
    linkText: "훅 설정"
  - title: "여러 데이터베이스를 하나의 도구로"
    details: "PostgreSQL, MySQL, MariaDB, SQLite, Oracle, SQL Server, ClickHouse, TiDB, Redshift를 지원합니다."
    link: "./databases"
    linkText: "지원 확인"
  - title: "SQL과 스크립트 마이그레이션"
    details: "SQL, TS, JS, MJS 파일로 마이그레이션을 작성할 수 있습니다."
    link: "./scripting"
    linkText: "스크립트 작성"
  - title: "여러 데이터베이스 업데이트"
    details: "같은 파일을 병렬 실행하고 데이터베이스별 이력과 결과를 관리합니다."
    link: "./configuration#multiple-databases"
    linkText: "여러 연결 설정"
  - title: "환경 변수 설정"
    details: "프로젝트 설정은 YAML에 저장하고 환경 변수로 환경별 연결을 선택합니다."
    link: "./configuration#environment-variables"
    linkText: "연결 설정"
  - title: "SSH 터널과 프록시"
    details: "암호, 개인 키, SSH Agent를 지원하며 SOCKS5 또는 HTTP CONNECT로 점프 서버에 연결할 수 있습니다."
    link: "./ssh-tunnels"
    linkText: "원격 연결"
  - title: "미리 보기, 검증, 되돌리기"
    details: "실행 전 계획을 확인하고 적용한 파일의 변경을 감지하며 Down으로 버전을 되돌립니다."
    link: "./applying"
    linkText: "변경 실행"
---
