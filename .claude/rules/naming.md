# Naming Conventions

與語言無關的命名規範。**大小寫、檔名格式一律 follow 該語言自身的慣例**，本檔只規定「名字怎麼取」。

> 本檔的資料夾路徑（`domain/models/...`、`domain/interface/`）與層後綴是分層架構的寫法。本專案採用 Go Package-by-Feature，位置與後綴以 [architecture/go-package-by-feature.md](architecture/go-package-by-feature.md) 的「與共用規則的差異」表為準。

## 通則

- **命名一律全名，避免縮寫**（`MaxSpawnDepth` 不寫 `MaxSpDepth`、`ChangedSection` 不寫 `ChgSec`）。慣用且無歧義的縮寫（`ID`、`URL`、`PTY`、`DTO` 這類）可用。
- 識別字的大小寫風格 follow 語言慣例（Go：匯出 `PascalCase` / 未匯出 `camelCase`；C#：`PascalCase` / `_camelCase`；TS：`camelCase`…）。
- DB 表 / 欄位用該 ORM 的預設慣例，名稱本身一樣要全名不縮寫。

## 動詞、名詞與是非值

- **做事的 function 用動詞開頭**，連同受詞要看得出對誰做什麼：`deliverToParent`，不是 `give`。
- **取值與資料用名詞**（Go 不加 `Get`）：`Status()`、`PairingCode()`。名詞不拿來當動作，動詞不拿來當資料。
- **回傳是非的 function 讀起來是一句問句**：`IsIdle`、`HasTriesLeft`、`NeedsModels`、`CanBeWoken`；不是 `ModelsDue`、`OnToggle`。
- **做了動作又回傳是非的，名稱說動作，註解說回傳值的意思**；兩者說不清就拆開。
- **是非欄位離開型別單看也要懂主詞與受詞**：`message.wakesRecipient`，不是 `message.wakes`；`CreatedForAgent`，不是 `Cut`。
- **Go 慣用的寫法照用**，不硬加 `Is`：形容主體本身的 `Enabled`、`Installed`、`Revoked`，以及 `Close`、`String`、`Len`。只改會讀錯的。
- **同一個動作全專案只用一個動詞**：

| 動作 | 動詞 |
| :--- | :--- |
| 依識別取一筆，找不到是錯誤 | `FindByXxx`（Repository）、`Get`（UseCase） |
| 列出一組 | `List` |
| 永久刪掉紀錄 | `Delete` |
| 從集合或畫面拿掉、資料仍在 | `Remove` |
| 畫成文字 | `render` / `Render`；畫面的一部分畫自己用 `View` |
| 檢查自己的資料對不對，只回傳錯誤 | `Validate` |
| 依規則判斷可不可以，只回傳錯誤 | `CheckXxx`（`CheckOverlap`），不用 `CanXxx`（那是是非）也不用 `RefuseXxx` |
| 檢查這次呼叫的人有沒有權限 | `RequireXxx`（只在 `authorization`） |
| 把拒絕寫回給呼叫者 | `refuse` / `Refuse` |
| 建構之後才補上的依賴 | `SetXxx` |

- **不用是非參數切換行為**：呼叫端只看得到 `true`。拆成兩個具名 method，或用具名的型別。純資料的是非值（畫面的 `focused`）可以。
- 名稱裡的 `And` / `Then` / `Or` 多半表示做了兩件事，先檢查能不能拆。

## 各層角色固定後綴

| 角色 | 後綴 | 層 |
| :--- | :--- | :--- |
| Domain service | `Service` | domain |
| Application | `Application` | application |
| Controller | `Controller` | controller |
| Repository | `Repository` | infrastructure |
| Proxy | `Proxy` | infrastructure |

`Service` 後綴**僅**用於跨物件的編排；單一物件的計算放它自己的 Domain Model。

### 外部資源一律用 `Proxy`

**只要是透過 API 呼叫外部資源 / 服務，封裝它的物件一律以 `Proxy` 結尾。** 不論對方是 REST、gRPC、GraphQL、訊息佇列或第三方 SDK。

- **介面**用「做什麼事」命名：`I{能力}Proxy`，放 `domain/interface/`。
- **實作**用「誰來做」命名：`{Provider}{能力}Proxy`，放 infrastructure。
- **不使用 `Client`、`Gateway`、`Adapter`、`Api`、`Connector` 等同義後綴。**
- **一個外部資源一個 Proxy**：所有對該資源的呼叫都從這個 proxy 出去，其他層一律透過介面呼叫，不得在 application / domain 直接碰第三方 SDK。
- Proxy 負責把外部回傳的原始格式**正規化成 VO** 再往內傳，不把 wire 格式漏進 domain。

只有存取自家資料庫的持久化物件用 `Repository`；其餘外部資源都是 `Proxy`。

## 資料物件命名

| 類別 | 規則 | 位置 |
| :--- | :--- | :--- |
| **Entity**（乾淨 Data Model，只有欄位） | 以領域語彙命名，**不加任何後綴** | `domain/models/entities/` |
| **Domain Model**（行為所在地） | **`Domain` 後綴** | `domain/models/domains/` |
| **DTO**（service 回傳給 application 的純資料） | `Dto` 後綴 | `domain/models/dto/` |
| **VO**（不可變、無行為的值物件） | **`Vo` 後綴** | `domain/models/vo/` |
| **Request**（endpoint 接收的 body） | `Request` 後綴 | controller 同層 |

- querystring / route 參數**不立 struct/class**，直接在 handler 內逐一解析。
- 回應**直接回傳 DTO**，不另立 `Response` 型別。

### 四種 model 的後綴一眼可辨

同一個領域概念會同時存在四種形狀，後綴就是它們的身分證——看到名字就知道它屬於哪一層、能不能帶行為、能不能離開 domain：

```
Agent           entity      只有欄位與持久化標註
AgentDomain     行為         由 entity 轉換而來，業務規則住在這裡
AgentDto        對外形狀      domain 交給 application 的唯一形狀
TerminalSizeVo  值           不可變、無行為
```

**Entity 是唯一不帶後綴的**，因為它是那個領域概念的本體；其餘三種都是它的某種投影，各自加上後綴表明自己是什麼。

## 介面：以「能力」抽象命名，不以「供應商」命名

- `interface` 只用於「行為契約」，一律 `I` 前綴。
- **集中放在 `domain/interface/`，一個介面一個檔案。**
- **實作檔內不得宣告任何 `interface`。**
- 不使用「port」一詞或資料夾。

### 介面只抽象「行為」，絕不抽象「資料」

**`interface` 的唯一用途是抽象業務層的 method——repository、proxy 這類「做什麼事」的契約。**
**資料一律用 `class` 定義，不論它是 entity、domain model、DTO、VO 還是 service 的參數。**

```
✅ interface IWorktreeProxy { add(...) }              ← 行為契約，有多個實作要替換（真的 git / 測試的 mock）
❌ interface TeamAgent { agentId, status }            ← 這是資料，該用 class / struct
✅ class TeamAgentDto { 建構子可驗證、可帶 toXxx() 轉換 }
```

判準很簡單：**它有沒有「多個實作要替換」？** 沒有就不該是 interface。一份資料形狀永遠只有一種樣子，抽成 interface 只是把 class 少寫了一個字，換來的是它從此無法帶建構子驗證、無法帶 `toXxx()` 轉換、也無法在執行期辨認型別。

**Service 接收的物件一律用 DTO。** 需要一組參數時，把它們封裝成 `XxxDto`，不要抽 interface，也不要直接用行內的匿名物件 / 字典型別當參數。DTO 因此是雙向的——它既是 domain 交給 application 的回傳形狀，也是 application 交給 domain 的輸入形狀。

### 核心原則

**介面命名要 focus 在「這個能力是什麼」，而不是「現在是誰在提供」。**

供應商或實作手段（`git` CLI、go-git、Claude Code、Codex CLI…）只是眾多可替換實作的其中之一。介面若綁死供應商，換一家就得多開一個介面，抽象就失效了。

```
❌ IGitCliProxy     ← 綁死實作手段，換成 go-git 就得再開 IGoGitProxy
✅ IWorktreeProxy   ← 綁定能力，git CLI 與 go-git 的實作都能實作同一個介面
```

| 介面（能力，抽象） | 實作（供應商，具體） |
| :--- | :--- |
| `IWorktreeProxy` | `WorktreeProxy`（`git` CLI；日後加第二種實作才改成 `GitCliWorktreeProxy` / `GoGitWorktreeProxy`） |
| `IProcessProxy` | `ProcessProxy`（PTY + process group） |
| `IProcessTreeProxy` | `ProcessTreeProxy`（macOS / Linux 以 build tag 分檔，同一個型別） |
| `IPrivateFileProxy` | `PrivateFileProxy`（本機檔案系統，只給擁有者讀寫） |

判斷方式：**如果明天換一家供應商，介面名字要不用改**——改到了就代表抽象層次不對。

### 同樣原則套用到所有角色

介面命名一律 follow **該角色自身的命名規則**，只是把具體實作細節抽掉：

| 角色 | 介面 | 實作 |
| :--- | :--- | :--- |
| Application | `I{用例}Application` | `{用例}Application` |
| Repository | `I{聚合}Repository` | `{聚合}Repository`（不叫 `ISqliteAgentRepository`） |
| Proxy | `I{能力}Proxy` | `{Provider}{能力}Proxy` |
| Background job | `IBackgroundJob` | `{工作}Job` |

Repository 的抽象維度是**聚合 / 資料**（`IAgentRepository`、`IViewedMarkRepository`），不是資料庫技術；Application 的抽象維度是**用例**，不是實作手段。

### 跨 feature 的消費端介面

一個 feature 在**同一個程序內**用到另一個 feature 的能力（例：orchestrator 要啟動 agent、建立 worktree、讀 project），
由**消費端**定義一個小介面，實作是提供端的 UseCase，由組裝根注入。這種介面不是外部資源，也不是自家資料庫：

- **不用** `Proxy`（只給外部資源）、`Repository`（只給自家持久化）、`Service`（保留給跨物件編排）、
  `Handler`（保留給對外入口）、`Manager` / `Helper` / `Utils`（見 [code-style.md](code-style.md)），
  也不用 `Client` / `Gateway` / `Adapter`。
- 命名：`I{主體}{能力名詞}`。主體是提供端的領域詞彙（Project、Worktree、Agent、Terminal…，見 UL-MAP）；
  能力名詞是**消費端實際呼叫的動詞**的施事名詞：

| 消費端呼叫的是 | 後綴 | 例 |
| :--- | :--- | :--- |
| 依識別取一筆、只讀 | `Reader` | `IProjectReader`、`IWorktreeReader` |
| 列出一組、只讀 | `Lister` | `IWorktreeLister` |
| 依一組鍵查出擁有者 | `Directory` | `ILiveAgentDirectory`、`ILiveTerminalDirectory` |
| 啟動 / 停止 / 查詢正在跑的東西 | `Runner` | `IAgentRunner` |
| 建立 / 取得 / 列出 / 移除一個供使用的東西 | `Provisioner` | `IWorktreeProvisioner` |
| 計數 / 量測 | `Counter` | `IWorktreeChangeCounter` |
| 為某件事做準備、事後收回 | `Preparer` | `IAgentLaunchPreparer` |
| 被通知一件已發生的事 | `Listener` | `IProjectCloseListener` |
| 只做一件事 | 該動詞的施事名詞 | `IWorktreeGarbageCollector` |

- orchestrator 原本的 `IWorktreeManager` 已依此拆成 `IWorktreeProvisioner` 與 `IWorktreeChangeCounter`（#27）。
- 呼叫的動詞湊不成一個施事名詞時，**拆成兩個小介面**（Go：small interfaces），不要退回 `Manager` 這種含糊名詞。
- 消費端只 import 提供端的 DTO、VO 與哨兵錯誤，不 import 提供端的 entity / domain model，也不形成循環 import。
- mock 放消費端的 `repository_mock.go`，型別名是介面名去掉 `I` 加 `Mock` 前綴（`MockAgentRunner`）。

## 具體實作：純角色名 + 必要的辨識前綴

實作**不帶 `I`**，也**不帶技術前綴**：

- `IAgentRepository` 的實作是 `AgentRepository`（**不是** `GormAgentRepository` / `SqliteAgentRepository`）

唯一可加的前綴是**供應商名**，且僅在該介面確實會有多個供應商實作時：

- `IAgentProgramProxy` → `ClaudeCodeAgentProgramProxy`、`CodexAgentProgramProxy` ✅（同時支援多種 agent 程式時，供應商是有意義的區分）
- `IWorktreeProxy` → `WorktreeExecProxy` ❌（「用子程序呼叫」是傳輸細節，不是區分維度）

若目前只有單一供應商且短期不會換，實作可直接用純角色名（`WorktreeProxy`），日後要接第二家時再加供應商前綴。

## 檔名

**檔名格式 follow 語言慣例**（Go：`snake_case.go`；C#：`PascalCase.cs`；TS：依專案既有風格），但一律遵守：

- **檔名必須對齊其主要型別 / 符號**，一檔一主角。
- 介面檔獨立成檔，檔名帶 `I` 前綴（依語言慣例轉寫，如 `i_worktree_proxy.go` / `IWorktreeProxy.cs`；Go Package-by-Feature 覆寫成放 `repository.go`，見架構檔）。
- 實作檔用實作本身的名字（純角色名，或帶供應商前綴）。
- mock 檔由 mocking 工具產生時，沿用工具的預設命名，不手改。

## 業務詞彙

**不得自創同義詞。** 若專案有維護通用語言地圖（UL-MAP / glossary），新增業務詞彙一律先進地圖，再進程式碼。
