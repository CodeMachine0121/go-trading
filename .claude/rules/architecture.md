# Architecture — 入口

本檔只做兩件事：

1. 告訴你**這個專案該讀哪一份架構規則**。
2. 列出**不論哪種架構都成立**的共用原則。

各架構自己的資料夾結構、層次、命名覆寫，寫在 `architecture/` 底下。

## 選架構

| 專案型態 | 讀哪份 |
| :--- | :--- |
| Go，依業務領域切資料夾（`internal/<feature>/`）— **本專案已選定** | [architecture/go-package-by-feature.md](architecture/go-package-by-feature.md) |

選定架構後，測試也讀對應的那份（見 [testing.md](testing.md)）。

> 要加新架構：在 `architecture/` 開一份新檔，在上表補一行；測試若有差異，`testing/` 也補一份。

## 共用原則（所有架構都成立）

### 依賴方向指向核心

- **依賴方向一律指向業務核心**；核心不認識 HTTP、ORM、任何第三方 SDK。
- 外部資源（DB、外部 API）一律**透過介面**被核心使用，實作放在基礎設施那一側（DIP——細節依賴抽象）。
- **組裝根**（如 `main`、`Program`）是唯一知道所有具體型別的地方，負責 DI 組裝、設定讀取、路由註冊。其他地方不准自己 `new` 依賴。
- 應用程式原始碼放在語言慣用的內部目錄（Go 的 `internal/`、.NET 的專案資料夾），**不對外暴露**。
- **不使用「port」一詞或資料夾**——對外抽象一律稱「介面」。

### 行為住在它操作的資料旁邊

#### model 內一律不得有 `static` method

**entity、domain model、DTO、VO 一律不得有任何 `static` method**，不論公開或私有。model 是資料，不是工具箱。

最常見的違規是**用 static 做 model 之間的轉換**：

```
❌ AgentDomain.fromEntity(agent)          ← 轉換掛在目標身上，還是個 static
❌ TerminalSizeVo.fromString("120x40")   ← 名為工廠，實為 static 工具
✅ agent.toDomain()                      ← 轉換掛在來源身上，是 instance method
✅ new TerminalSizeVo(120, 40)           ← 建構就用建構子，正規化寫在建構子內
```

**要從 A 變成 B，method 就寫在 A 身上，叫 `toB()`。** 轉換讀的是 A 的 property——寫在 B 上就得把 A 整個傳進去，那正是 Feature Envy。

建立時的驗證或正規化（非法 enum → 安全預設值、數值 clamp），**一律寫在建構子裡**，不為此開 static 工廠。
（沒有建構子語法的語言，如 Go，慣用的 `NewXxx` 就是建構子，不算 static。）

#### `private static` 一律不留

看到 `private static`，**不要只是改成 public**。三步搬家：

1. **看它的參數來自哪一個 module** —— 參數是誰，行為就屬於誰（Feature Envy）。
2. **把參數換成該 module 本身**，把整個 method **搬進那個 module**。
3. 搬進去後，method 內部**改用自身的 property 運算**，參數就消失了。

```
❌ service 裡的 private static ToDto(entity)      ← 參數全部來自 entity，行為卻住在 service
✅ entity 自己的 ToDto() → 回傳一個新的 DTO       ← 由 entity 實例呼叫，內部讀自身 property
```

這類「資料形狀轉換」不算業務邏輯，放在 entity 上沒問題。

#### `private` method 也要先過門檻

| 被用在幾處 | 做法 |
| :--- | :--- |
| **至少兩處** | 有共用價值，可以留成 private helper；幾處都在同一個 method 裡也算 |
| **只有一處** | **直接 inline 回原本的 method** |

例外：只為了框住一段鎖（`defer Unlock()`）的 private method 可以留，讓 public method 在鎖放開後才呼叫外部（listener、callback），避免持鎖回呼造成死結。例：`RemovalRequestUseCase` 的 `enqueue`。

抽 method 的理由只有「消除重複」與「行為屬於別人」，不是「這段太長」。太長是拆物件的訊號。

門檻同樣適用於未匯出的 package 層級 function（Go）。**不准用改成 public、或包一個沒有自己資料的新型別來繞過。**
`go run ./tools/singleuse`（CI 也會跑）會抓出只被一處使用的 private function / method。同意過的例外與理由列在
`tools/singleuse/exceptions.go`；沒有 owner 同意不准自己加，不再需要的要刪掉。
不算違規的有：建構子 `newXxx`、介面需要的 method、由自己型別以外呼叫的 method。
一個型別的 `private` method 超過 5 個，就檢查它是不是揹了別人的責任。

#### 兩處相同的程式碼放哪裡

照順序選，前一個不適用才看下一個：

1. **只用到資料本身** → 該 DTO / Domain Model 的 public method（例：一組成員裡「除了呼叫者以外的」）。
2. **需要 UseCase 的依賴，且至少兩處使用** → UseCase 的 `private` method（例：`CloseBoard` 與 `StopWithTeam` 都要「同時停止一組 agent」）。
3. **有自己的狀態與責任** → 新的物件。

#### 一個 function 最多做五件事

- 一件事＝**一個說得出名字的步驟**（「存訊息」「叫醒收件人」）。驗證、錯誤處理、log 不算。測試不受此限。
- 超過時依上面的順序把行為搬到擁有它的物件，**不是**切成一串只用一次的 `private` method。
- 組裝根與分派表（一個 key 對一個動作）以「一組同類的註冊」算一件事。
- 參數最多 5 個、回傳值最多 3 個，超過就封裝成具名的物件；建構子注入的依賴不算。
- 巢狀最多 3 層。

### `utilities/`

唯一允許放 helper 類別的地方，且只收「不得已」的純技術性工具（門檻見 [code-style.md](code-style.md)）。預設不該有東西進去。
