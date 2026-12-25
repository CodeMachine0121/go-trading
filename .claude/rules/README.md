# Rules

**與程式語言無關**的實作規範（架構、命名、風格、測試、流程），不含任何產品／業務知識。
大小寫、檔名格式、lint 工具一律 follow 各語言自身的慣例；本目錄只規定「怎麼設計、怎麼命名、怎麼測」。

產品知識（專案介紹、環境變數、API 路由、領域詞彙）請另外寫在專案自己的文件，不要放進本目錄，也不要放進 `CLAUDE.md`——`CLAUDE.md` 只負責指路：什麼情境該讀哪一份規則。

## 共用規則

| 檔案 | 內容 |
| :--- | :--- |
| [architecture.md](architecture.md) | **架構入口**：選哪份架構檔、依賴方向、組裝根、**model 內禁 static（含 `fromXxx` 轉換）**、禁 private static（三步搬家）、private inline 門檻 |
| [naming.md](naming.md) | 命名規範：角色後綴、entity / `Domain` / `Dto` / `Vo` / `Request` 四種 model 後綴、**介面只抽象行為不抽象資料**、介面以**能力抽象**命名（`I` 前綴）、外部資源一律 `Proxy` 結尾、檔名對齊主型別 |
| [code-style.md](code-style.md) | 寫法：禁任意型別、宣告即賦值、行為掛物件、**禁 static helper class（不得已才放 `utilities/`）**、錯誤處理、Go 寫法、註解、給人看的文字 |
| [refactoring.md](refactoring.md) | **重構**：什麼不能變、看到什麼做什麼、先搬行為再改名、對外名稱保留舊名、途中發現的問題一起修 |
| [persistence.md](persistence.md) | **一律 Code First**、schema sync 交給 ORM、禁手寫 SQL/DDL、一 entity 一 repository |
| [testing.md](testing.md) | **測試入口**：選哪份測試檔、**只測業務行為**、**只用 mocking 套件 mock 介面（禁手寫 Fake）**、內部邏輯用真實實例 |
| [background-jobs.md](background-jobs.md) | 背景 job 配置、`IBackgroundJob`、排程器、間隔與總開關 |

## 依架構選讀

| 架構 | 架構檔 | 測試檔 |
| :--- | :--- | :--- |
| Go Package-by-Feature（本專案採用） | [architecture/go-package-by-feature.md](architecture/go-package-by-feature.md) | [testing/go-package-by-feature.md](testing/go-package-by-feature.md) |

> 其他架構（layered、go-library、frontend）未納入本專案。
>
> **程式碼正在搬到這個架構**：哪些 feature 已搬、未搬的資料夾適用哪些規則，見架構檔的「遷移狀態」。

架構檔與共用規則衝突時，**以架構檔的「與共用規則的差異」表為準**。
