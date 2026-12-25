# Code Style

大小寫、格式、lint 設定 follow 各語言自身的官方慣例與工具。前半是跨語言都成立的原則，後半是本專案的 Go 寫法、註解與
給人看的文字。**新程式碼要讀起來像同一個人寫的**：動手前先看同一個資料夾裡最接近的檔案，照它的寫法。

## 型別要明確

- **禁止用「任意型別」當資料多型手段**（`any` / `object` / `interface{}` / `dynamic` / `Map<String, Object>`）。
- 需要多型時用**具名介面或明確的聯合型別**。
- 唯一可接受的情境：泛型型別參數，以及對接第三方 SDK 時它自己要求的鬆散結構（如 JSON schema 定義），且需侷限在 infrastructure 層內。

## 變數宣告當下即賦值

禁止「先宣告、後賦值」。

```
// ❌
var total
total = calculate()

// ✅
total = calculate()
```

例外：序列化 / binding 的 decode 目標（需要先有一個空殼給框架填）。

## 行為掛在物件上

- 業務計算一律是 **Domain Model 的 method**，不是散落的靜態工具函式。
- **model 內禁止任何 `static` method**（entity / domain model / DTO / VO 皆然），含看似無害的工廠與轉換。建構用建構子，轉換用來源身上的 `toXxx()`——詳見 [architecture.md](architecture.md)。
- **禁止 `private static` method**：它的參數屬於誰，就把 method 搬進誰裡面，改用自身 property 運算。
- **`private` method 至少兩處使用才留**，否則直接 inline。
- 詳細做法與範例見 [architecture.md](architecture.md) 的「行為住在它操作的資料旁邊」。
- 例外：真正無狀態的轉換模組（parser、formatter）可用純函式，見下方 helper 門檻。

### 禁止 static helper class

**不准開 `XxxHelper` / `XxxUtils` / `XxxManager` 這類「一堆靜態方法的雜物櫃」。**

看到想寫 helper 的衝動，先照 [architecture.md](architecture.md) 的三步搬家：這個方法的參數屬於誰，就搬進誰裡面。多數 helper 的存在，只是因為行為沒有放回它的資料旁邊。

**真的不得已**才建立 helper 類別，門檻是**全部**符合：

1. 完全無狀態（唯一例外：純技術性的同步工具，例如依鍵上鎖的 mutex），且**不碰任何領域資料**（碰了就該是 Domain Model 的行為）
2. 沒有任何一個既有物件「擁有」這個行為——搬給誰都不合理
3. 純技術性轉換或框架黏合（格式解析、編碼轉換、字串正規化）

符合的話：

- **一律放 `utilities/` 資料夾**，不散落在各層。
- 命名照該語言慣例，但職責要具體（`DateFormatter` 優於 `CommonUtils`）。
- 不放任何業務規則。**業務規則進了 `utilities/` 就是設計錯了。**

## 錯誤處理

- 對外邊界（外部 API、DB）的錯誤要**包成領域可辨識的錯誤**（哨兵錯誤 / 具名例外），讓 controller 能對映狀態碼，而不是把底層錯誤原封丟出去。
- 往上傳時補上「在做什麼」並保留原因：`fmt.Errorf("cannot merge %s: %w", name, err)`。用 `errors.Is` / `errors.As` 判斷，不比對文字。
- 錯誤文字小寫開頭、結尾不加句號。正式程式碼不用 `panic`。
- 錯誤要嘛處理、要嘛往上傳，不要又記錄又往上傳。

## Go 寫法

- **先排除，再做事**：不符合的情況先 `return`，主要流程留在最左邊，不寫 `else` 包住整段。
- 只在 `if` 裡用到的值，宣告在 `if` 裡：`if agent, found := p.shown.ByID(id); found { … }`。
- 找不到是正常情況時回傳 `(值, found bool)`；是錯誤時回傳哨兵錯誤。不用空字串或 `nil` 暗示。
- 多個條件挑一個時用 `switch`，不用一長串 `else if`。
- 能用標準函式庫（`slices`、`maps`、`min`、`max`、`cmp`）就不自己寫迴圈。
- 變數名是完整的字（`agent`、`worktree`、`index`），不是 `a`、`wt`、`i2`。receiver 用短名稱（多半是型別的第一個字母），同一個型別都用同一個。
- 常數與哨兵錯誤放在檔案上方並有名字；程式中間不出現沒有解釋的數字。
- 建構子用 `NewXxx`，回傳後就能用，不要求呼叫者再補步驟。
- 固定的選項對應用 `map` 或表格，不寫成重複的分支。

## 註解

- 英文，完整句子，120 字寬換行。匯出的型別、function 與介面的 method 要有註解；只為了滿足介面、名稱已說清楚的可以省略。
- 寫**讀程式碼看不出來的事**：回傳值的意思、什麼時候為空、為什麼這樣做、誰依賴這個順序。不重述程式碼。
- 說明現在是什麼，不寫改版歷史（「以前是…」「新增…」），也不放需求編號。那些屬於 commit 與 `.sdd/`。
- 不留 `TODO` / `FIXME`、不留註解掉的程式碼。
- 用 `.sdd/UL-MAP.md` 的詞，大寫的領域詞彙（Board、Worktree、Daemon）照地圖寫。

## 給人看的文字

畫面、CLI 與錯誤訊息都適用：

- 英文，簡短，說發生了什麼、接下來能做什麼。同一件事到處用同一個詞。
- 數量用 `utilities/plural`：`1 file changed`、`2 files changed`，不寫 `file(s)`。
- 來自 agent、repository 或裝置的文字（名稱、路徑、訊息、diff）印出前一律經過 `utilities/terminaltext`。
- 不印出或記錄 token、密鑰與個人資料。
