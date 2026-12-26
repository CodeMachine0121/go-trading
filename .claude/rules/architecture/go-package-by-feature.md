# Architecture — Go Package-by-Feature（業務領域分層）

> 先讀 [../architecture.md](../architecture.md) 的共用原則（依賴方向、禁 static、三步搬家）。本檔只寫這個架構特有的部分。

適用：產品 / 平台等級的 Go 專案。本專案（go-trading）是 HTTP 後端（Gin）+ PostgreSQL（GORM）+ 背景 job，可以同時跑多台分身。

**同一個業務模組的資料模型、商業邏輯、介面定義與測試集中在同一個資料夾**。高內聚、低耦合，不用跨資料夾跳轉，也避免循環依賴。

## 遷移狀態

> **程式碼正在搬。** 27 個 feature 裡**已搬完的有：`market`、`user`、`requestadmission`、`connectorauthorization`、`telegramdelivery`、`binancetradingkey`、`tradingsymbol`、`kcandle`、`contractmarketdata`、`contractkcandle`、`kcandlesummary`、`position`、`contractorderflow`、`livefollow`、`watchlist`、`chartdrawing`、`strategyscript`、`indicator`、`tradingstrategy`、`pendingmessage`、`autoorder`、`backtest`、`strategybot`、`tradejournal`、`symbolscreening`、`assistant`**。其餘仍在分層的資料夾裡（`controller`、`application`、`domain`、
> `infrastructure`、`job`），本檔其餘各節對它們寫的是**目標**，不是現況。

**怎麼判斷一段程式碼搬了沒：看路徑。** 在 `internal/<feature>/`（下面目錄結構列出的 feature）裡就是已搬；在舊的層資料夾裡就是未搬。

| 規則 | 未搬的資料夾 | 已搬的資料夾 |
| :--- | :--- | :--- |
| 檔案放哪裡 | 留在原來的層（見下表），不自己先搬 | 本檔的目錄結構與角色檔 |
| 角色後綴 | `Service`、`Application`、`Controller` | `UseCase`、`Handler` |
| 介面 | `internal/domain/interface/`，一介面一檔 | 消費它的 feature 的 `repository.go` |
| mock | gomock，`internal/domain/interface/mocks/` | gomock，同資料夾的 `repository_mock.go`（Phase 7 改 testify/mock） |
| 測試 | 該層的 `tests/`，外部 `<pkg>_test` package | 同資料夾、同一個 package |
| 路由註冊 | `cmd/server/<feature>_registration.go` 的 `<feature>Deps.register`，由 `dependencies.go` 的 `registerRoutes` 由下往上呼叫；它要往上問的 service 先在 `upward_services.go` 建好 | feature 自己的 `Register(router, Deps)` |
| 其他共用規則（命名、寫法、註解、五件事、`private` 門檻、Code First） | 新寫與改到的程式碼照做；沒碰到的舊程式碼不順手改 | 全部照做 |

未搬的資料夾裡，新檔案放這裡：

| 東西 | 位置 |
| :--- | :--- |
| Entity / Domain Model / DTO / VO | `internal/domain/models/` 的 `entities/` / `domains/` / `dto/` / `vo/` |
| Domain Service（application 的唯一入口） | `internal/domain/service/` |
| 用例編排，只拿得到 DTO | `internal/application/` |
| Gin handler 與 `XxxRequest` | `internal/controller/`、`internal/controller/models/` |
| Repository 實作、schema 同步 | `internal/infrastructure/persistence/` |
| 外部資源的 Proxy 實作 | `internal/infrastructure/` 的 `marketdata/`、`exchange/`、`script/`、`assistant/`、`messaging/`、`security/`、`clock/` |

搬遷期間的規則：

- **舊的層可以 import 已搬的 feature；已搬的 feature 絕不 import 舊的層。** 所以由下往上搬，一個 feature 一個 PR。
- 搬的 PR 只搬：程式碼、測試、mock、路由註冊與 `.sdd/REVIEW.md` 的路徑一起走。行為整理留到搬完之後。
- **暫時的例外：feature 之間可以 import 彼此的 entity 與 domain model。** 共用規則只准 DTO、VO 與哨兵錯誤；現在有幾十對
  feature 做不到，搬完再補讀取用的 model。新寫的程式碼不要再增加這種 import。這條例外比本節活得久，所以差異表也有一列。
- 全新的功能：它需要的東西都已搬完，就直接開 `internal/<feature>/`；還有依賴沒搬，就照未搬的規則放在舊的層。
- `cmd/server/import_levels_test.go` 讀每個 feature 的 import，對照下面「誰可以 import 誰」的層級；往上、同級或指向舊的層都會失敗，
  沒列進層級表的資料夾也會。
  放在 `<feature>_test` package 的測試也照查：它需要的較高 feature 或舊的層，逐一登記在該檔的 `externalTestImports`；不再需要的登記也會失敗。
- 每搬完一個 feature，更新本節開頭的說明；全部搬完就刪掉本節。

## 目錄結構

```text
go-trading/
├── cmd/
│   ├── server/
│   │   ├── main.go            # 進入點：先判斷是不是算式隔間的子程序，再讀設定、開資料庫、啟動與有序關機
│   │   ├── dependencies.go    # 組裝根：registerFeatures() 由下往上組一次 Repository / Proxy → UseCase → Handler
│   │   └── cors_middleware.go # 整個 engine 共用的 middleware
│   └── migrate/               # 套用 schema 與登錄預設交易標的的指令（server 啟動時不動 schema）
├── internal/                  # 私有程式碼（編譯器保護，外部不可 import）
│   │   # ── 共用詞彙：沒有資料表、沒有路由、沒有 UseCase ──
│   ├── market/                # 市場與交易時段、彙總刻度、觀察區間、行情種類、代號驗證
│   ├── position/              # 方向、部位大小、成本、滑價、止盈止損、現貨與合約部位、信號
│   │   # ── 行情資料 ──
│   ├── tradingsymbol/         # 【業務領域模組】範例：已登錄的交易標的（現貨與合約）、合約交易規格
│   │   ├── entity.go          # 乾淨的資料模型：只有欄位與 ORM tag
│   │   ├── domain.go          # Domain Model（XxxDomain）與哨兵錯誤：業務行為住這裡
│   │   ├── dto.go             # 進出的資料物件（XxxDto）
│   │   ├── vo.go              # 不可變的值（XxxVo）
│   │   ├── repository.go      # 消費端介面（Repository / Proxy / 跨 feature 介面）
│   │   ├── repository_mock.go # 介面的 mock
│   │   ├── usecase.go         # 商業邏輯（struct + method）
│   │   ├── usecase_test.go    # UseCase 測試
│   │   └── delivery.go        # Gin Handler、XxxRequest 與 Register(router, Deps)
│   ├── watchlist/             # 觀察清單與合約追蹤名單
│   ├── kcandle/               # 現貨 K 線：儲存、序列、抓取、歷史同步
│   ├── contractkcandle/       # 永續合約 K 線，自成一條路徑；可以用現貨的規則，反過來不行
│   ├── kcandlesummary/        # 留存彙總的補齊輪（現貨與合約）
│   ├── contractmarketdata/    # 資金費率、持倉統計、維持保證金分級
│   ├── contractorderflow/     # 合約訂單流足跡，只放在記憶體
│   ├── livefollow/            # 現貨與合約的即時跟盤
│   │   # ── 策略與交易 ──
│   ├── strategyscript/        # 策略腳本、旋鈕、用量與市集
│   ├── indicator/             # 用腳本計算指標；算式隔間的介面
│   ├── tradingstrategy/       # 交易策略、信號來源、條件樹
│   ├── backtest/              # 現貨 / 合約 / 定期定額 / 投資組合重演、參數掃描、滾動驗證、回測輪次
│   ├── strategybot/           # 策略機器人、輪次、部位計畫
│   ├── autoorder/             # 自動下單的佇列與執行（會動到真的錢）
│   ├── pendingmessage/        # 待送訊息的佇列
│   ├── tradejournal/          # 現貨與合約交易日誌、標籤、設定、實盤 vs 回測
│   ├── symbolscreening/       # 標的篩選
│   ├── chartdrawing/          # 看盤繪圖
│   ├── assistant/             # 行情對話助手、助手查詢、待確認修改；沒有人 import 它
│   │   # ── 使用者、授權與運作 ──
│   ├── user/                  # 帳號、session、登入、驗證 middleware；不 import 任何 feature
│   ├── connectorauthorization/ # 外掛授權（OAuth）
│   ├── telegramdelivery/      # Telegram 推送設定與測試訊息
│   ├── binancetradingkey/     # 封存的幣安交易金鑰
│   ├── requestadmission/      # 請求節流、即時串流名額、內容大小上限
│   ├── replica/               # 分身心跳、值班租約、中斷工作的清理
│   │   # ── 不是 feature ──
│   ├── job/                   # 背景 job 與 JobScheduler；用到的 feature 能力在 repository.go 定義成介面
│   ├── config/                # 環境變數（server 與 migrate 共用）
│   ├── domainerror/           # 跨 feature 共用的哨兵錯誤
│   ├── testsupport/           # 多個 feature 的測試共用的準備程式；正式程式碼不得 import
│   ├── utilities/             # 不得已的純技術工具
│   │   ├── wiretypename/      # 型別搬家後，回答裡仍顯示舊的 package 名稱
│   │   ├── nullabledecimal/   # 把可以沒有值的精確小數轉成資料庫欄位，以及轉回來
│   │   ├── submitteddecimal/  # 外面送進來的數字：位數與大小先檢查過，才變成精確小數
│   │   └── bearerheader/      # 從 Authorization 標頭取出 Bearer token
│   └── infrastructure/        # 基礎設施實作
│       ├── postgres/          # GORM + PostgreSQL 的 Repository 實作、連線、SchemaMigrator
│       ├── binance/           # 幣安行情、下單與金鑰驗證的 Proxy
│       ├── fugle/             # 台股行情的 Proxy
│       ├── marketrouting/     # 依市場把呼叫分給對的行情來源
│       ├── venuehttp/         # 行情來源共用的 HTTP client 與請求節拍
│       ├── yaegi/             # 算式隔間（子程序 + 內嵌直譯器）的 Proxy
│       ├── claude/            # 行情助手的 Proxy
│       ├── telegram/          # 送訊息的 Proxy
│       └── security/          # 密碼、token、密文封存、隨機識別碼的 Proxy
├── test/
│   └── acceptance/            # AC 整合測試（build tag: acceptance）
├── tools/
│   ├── declarationdiff/       # 比對兩個 commit：搬走的宣告，內容有沒有變
│   ├── singleuse/             # CI 檢查：只被一處使用的 private function / method
│   └── testshards/            # 把一個 package 的測試分給幾個程序同時跑
├── postman/                   # API 的 collection 與 environment
├── go.mod
└── go.sum
```

### 誰可以 import 誰

只能 import 比自己低的層級；同一級之間也不互相 import。要用到上面的能力，就在自己的 `repository.go` 定義介面，由組裝根注入。

| 層級 | Feature |
| ---: | :--- |
| 0 | `market`、`user`、`requestadmission`、`replica` |
| 1 | `connectorauthorization`、`telegramdelivery`、`tradingsymbol` |
| 2 | `binancetradingkey`、`kcandle` |
| 3 | `contractmarketdata` |
| 4 | `contractkcandle` |
| 5 | `chartdrawing`、`contractorderflow`、`kcandlesummary`、`livefollow`、`position`、`watchlist` |
| 6 | `pendingmessage`、`strategyscript` |
| 7 | `autoorder`、`indicator`、`tradingstrategy` |
| 8 | `backtest`、`strategybot` |
| 9 | `assistant`、`symbolscreening`、`tradejournal` |

## 角色

| 檔案 | 角色 | 規則 |
| :--- | :--- | :--- |
| `entity.go` | Entity（資料模型） | **只有欄位、ORM tag 與 `TableName()`**，不放業務邏輯。可帶 `ToDomain()` / `ToDto()` 這類形狀轉換 |
| `domain.go` | Domain Model | `XxxDomain` 後綴，哨兵錯誤也放這裡。**所有計算、驗證、狀態轉換都放這裡**。用 `NewXxxDomain(...)` 建立，正規化 / clamp 寫在裡面。不為它定介面 |
| `dto.go` | 進出形狀 | 資料，加上只讀自身欄位的查詢（例：從一組成員挑出某些成員）；業務規則仍屬 Domain Model。欄位的 `json` tag 就是 API 的對外名稱 |
| `vo.go` | 值物件 | `XxxVo` 後綴，不可變。很少時可以放在 `domain.go` |
| `repository.go` | 消費端介面 | 由**消費端（UseCase）**定義：Repository、Proxy、跨 feature 介面（命名見 [../naming.md](../naming.md)「跨 feature 的消費端介面」） |
| `usecase.go` | 商業邏輯 | **struct + method**，用 `NewXxxUseCase(...)` 注入依賴與設定。由原本的 Application 與 Domain Service 合併而來 |
| `delivery.go` | 對外入口（Gin） | **struct + method**。只做 `XxxRequest` 綁定 / 驗證、把業務錯誤轉成 HTTP 狀態碼。每個 feature 自帶 `Register(router gin.IRouter, deps Deps)`，組裝根一行呼叫一個 |
| `cmd/server/dependencies.go` | 組裝根 | 啟動時由下往上組一次：`Repository / Proxy → UseCase → Handler`，再用各 feature 回傳的 UseCase 組出背景 job |

- **一個角色檔混了幾種職責時，依職責拆成 `<職責>_<角色>.go`**（例：`code_domain.go`、`recurring_deposit_domain.go`、
  `authentication_delivery.go`），測試檔跟著拆（`<職責>_<角色>_test.go`）。依職責拆，不依行數拆；同一個 struct 的
  method 可以分在同 feature 的幾個檔案裡。
- 提供給行情助手的查詢工具也是對外入口：`assistant/<主題>_query_delivery.go`。
- **拿著「一件正在跑的工作」的物件**（取消函式、完成訊號、共用連線）自己一個檔案，放在用它的 UseCase 旁邊，不加角色後綴
  （例：`autoorder/run.go`）。它只拿執行機制；業務規則仍放 Domain Model。
- **Handler 內嚴禁直接 `new` UseCase 或 DB 連線。** 一律從建構子注入。
- UseCase 的呼叫鏈：

```
UseCase → repository 介面拿到 entity → entity.ToDomain() → 執行業務行為
        → domain.ToEntity() 存回 / domain.ToDto() 回傳
```

- **entity 與 domain model 不直接回給 Handler**，一律先轉成 DTO。
- `internal/infrastructure/` 實作 feature 定義的介面；依賴方向是 infrastructure → feature，不能反過來。

### 組裝根要守住的順序

- 算式隔間的子程序判斷必須是 `main` 的第一件事。
- CORS 與節流的 middleware 裝在任何路由之前：Gin 在註冊路由的當下就複製全域 middleware。
- 每條路由的守衛（要不要登入、限不限網頁登入、限不限管理員）由組裝根傳進 `Deps`，搬動時不得改變。
- 只能有一份的東西只建一份：行情來源的節拍器、留存彙總的補齊、訂單流的記憶體、登入身分的快取、job 與路由共用的 UseCase。
- 依賴方向往上的介面，用建構之後的 `SetXxx` 補上。
- 關機順序：job 停止接新的一輪 → 收掉即時跟盤 → 等請求收完 → 最後才交出值班租約。

## 介面：什麼要抽，什麼不抽

遵循 Go 的 **"Accept interfaces, return structs"**，不過度設計。

| 東西 | 抽介面？ | 怎麼注入 |
| :--- | :--- | :--- |
| 碰外部的元件（Repository、Proxy） | **要**，定義在消費端 | 實作由組裝根注入；測試注入 mock |
| 另一個 feature 的能力（例：`strategybot` 用 `indicator`、`kcandle`） | **要**，定義在消費端，小而專 | 提供端的 UseCase 由組裝根注入；測試注入 mock |
| 內部純業務邏輯（演算法、計算元件） | **不要** | 直接注入**真實實例** |

被注入的內部元件**必須無狀態（stateless）**，避免並發請求時 data race。

## 與共用規則的差異（本架構覆寫）

採用本架構時，以下以本檔為準：

| 共用規則（[../naming.md](../naming.md) 等） | 本架構改成 |
| :--- | :--- |
| 介面集中在 `domain/interface/`、一介面一檔 | 介面放在**消費它的 feature 資料夾**的 `repository.go` |
| `Application` / `Controller` 後綴 | `UseCase` / `Handler`（檔名 `usecase.go` / `delivery.go`） |
| 檔名對齊主型別 | feature 內用角色當檔名（`entity.go`、`domain.go`、`usecase.go`…） |
| `Request` 是 HTTP endpoint 的 body | 不變。`Request` 帶 Gin binding tag，只留在 `delivery.go`，進 UseCase 前先轉成 `Dto` |
| UseCase 的參數用 DTO | 三個以上的值才封裝；`(viewerID, id)` 這種一兩個值直接傳 |
| 外部資源指外部 API | 算式隔間（子程序）、密碼與 token 運算、密文封存、隨機識別碼也算外部資源，一律走 `Proxy`：`IIndicatorScriptProxy`、`IPasswordProofProxy`、`IAccessTokenProxy`、`ISecretSealProxy` |
| mock 時間 | 需要「現在」的地方注入 `now func() time.Time`。未搬的資料夾仍用 `IClockProxy`，各 feature 搬的時候才換 |
| 消費端只 import 提供端的 DTO、VO 與哨兵錯誤 | **暫時的例外**：既有的跨 feature entity 與 domain model import 可以留著，新的不准加。刪掉「遷移狀態」一節之後仍然有效，直到後續工作把剩下的幾對清完，才刪掉這一列。「誰可以 import 誰」的層級不因此放寬 |
| `RequireXxx` 只在 `authorization` | 登入與身分的守衛在 `user`（`RequireSignIn` 這類） |
| 金額（共用規則未規定） | 價格、數量、金額、費用、停損**一律用 `shopspring/decimal`**，禁用浮點數；非金額的權重、比例、分數、指標值可用 `float64` |
| 給人看的文字用英文 | API 的錯誤與說明文字、送出的訊息用**繁體中文**，照 `.sdd/UL-MAP.md` 的詞，會回給使用者的哨兵錯誤也是。程式碼、註解、測試名稱、commit 與日誌用英文 |
| `utilities/plural`、`utilities/terminaltext` | 本專案沒有，不適用 |
| Code First，名稱用 ORM 的預設慣例 | 名稱一律用 tag 寫明，不靠 GORM 從 Go 名稱推導，見下面「資料庫與 JSON 的名稱要釘住」 |
| 禁止手寫 SQL | 只有下面「GORM 做不到的 SQL」可以。測試程式碼可以用原生 SQL 塑造舊版 schema、讀系統目錄或準備 ORM 做不到的狀態，仍走參數化介面 |
| 啟動時由 ORM 同步 schema | server 啟動時**不動** schema，一律由 `cmd/migrate` 明確套用；多台分身同時啟動時以資料庫鎖輪流 |
| 總開關與間隔的例子（`CAJEX_*`、`--background-jobs`） | 只用環境變數。總開關是 `BACKGROUND_JOBS_ENABLED`；分身心跳不受它管。解析、預設值與驗證都在 `internal/config/`，不另開 `BackgroundJobSettingsDomain`。有些 job 的間隔目前不能用 `0` 停用，那是另外的功能，不在重構裡補 |
| 背景 job 失敗只記錄錯誤 | 另外，長時間的工作要留下輪次記錄，見下面「長時間工作的輪次記錄」 |
| 測試替身、測試檔位置 | 見 [../testing/go-package-by-feature.md](../testing/go-package-by-feature.md) |

共用規則裡舉的 Cajex 例子在這裡的對應：`cmd/cajex/daemon.go` → `cmd/server/dependencies.go`；`git` → 行情來源與交易所；
PTY → 算式隔間；Daemon → server；Worktree 沒有對應，只當命名的例子看。沒列在表上的共用規則（禁 static、`toXxx()` 轉換、Proxy 命名、Code First…）照常適用。

### 資料庫與 JSON 的名稱要釘住

**改一個 Go 的名字，絕不能改到 schema 或已存的資料。** 這條長期有效，不只在搬遷期間：

- 每個會存進資料庫的 entity 欄位都寫明 `column:`。
- GORM 會從 Go 欄位或 struct 名稱取名的索引與外鍵，都在 tag 寫明名稱。
- 標籤關聯表的外鍵名稱來自 struct 名稱，tag 釘不住。所以 `ContractTradeRecord`、`SpotTradeRecord`、`TradeTag`
  這三個 struct **不改名**，除非先替關聯表寫一個明確的 join entity。
- 存成 JSON 的 DTO（含它裡面用到的型別），每個欄位都寫明 `json:`。內嵌的 struct 不加：加了，它的欄位會多包一層。
- 替既有欄位補 tag 時，照抄現在的名稱，大小寫也一樣；不順手加 `omitempty`。

### GORM 做不到的 SQL

正式程式碼只准這七句，每一句都在註解寫明原因，值一律走參數，不拼接字串：

| 在哪裡 | 句子 | 為什麼 |
| :--- | :--- | :--- |
| `SchemaMigrator` | `DROP INDEX`、`ALTER INDEX … RENAME` | GORM 在 PostgreSQL 產生的名稱帶 schema，語法不合法 |
| `SchemaMigrator` | `setval` | GORM 不能推進序號 |
| `SchemaMigrator` | `pg_advisory_lock`、`pg_advisory_unlock` | GORM 沒有資料庫鎖 |
| `KCandleRepository`、`KCandleContractRepository` | 找每個標的最新一根的 `CROSS JOIN LATERAL` | GORM 寫不出 lateral join，別的寫法會讀完每個標的的所有 K 線 |

`SchemaMigrator` 另外有六句 `CREATE UNIQUE INDEX … WHERE`。GORM 的 index tag 有 `where:`，寫得出來，所以它們**不是例外而是待改**：
另開一份工作改掉並附資料庫測試，不跟搬移混在一起。不要照著再寫新的。

### 長時間工作的輪次記錄

會活得比請求久的工作（回測、標的篩選、歷史同步、助手的一次回答）：

- **開始之前就寫下一筆記錄**，回給呼叫者它的識別；寫不下來就不開始。
- 狀態照該記錄自己的 VO：排隊的工作是 `queued` → `running` → `succeeded` / `failed` / `cancelled`；不排隊的從 `running` 開始。
  助手的回答完成時叫 `answered`。
- 失敗要留下說得出口的原因；結束的記錄不再改回進行中。
- 記錄寫明是哪一台分身在做。分身消失後，它留下的進行中工作由值班的分身標成失敗；每台分身啟動時也清一次。仍有心跳的分身，
  它的工作不准動。

## 測試

見 [../testing/go-package-by-feature.md](../testing/go-package-by-feature.md)。
