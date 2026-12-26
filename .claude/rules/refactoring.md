# 重構

重構是**只改寫法、不改行為**。程式碼該長什麼樣子寫在 [architecture.md](architecture.md)、[naming.md](naming.md)、
[code-style.md](code-style.md)；本檔規定怎麼從現況走到那裡。本專案正在依此搬到 Package-by-Feature，哪些資料夾還沒搬見
[architecture/go-package-by-feature.md](architecture/go-package-by-feature.md) 的「遷移狀態」。新寫的程式碼一開始就要符合
同一套標準，不留給下一次重構。

## 什麼不能變

- 使用者、前端與 `go-trading-mcp` 看得到的一切：HTTP 路由與狀態碼、JSON 欄位（含欄位順序、缺欄與 `null` 的差別）、
  助手工具、錯誤文字、存下來的資料。
- 測試的預期值。測試的名稱與寫法可以整理；**為了讓重構通過而改預期值，就代表行為變了。**
- 要改行為（包括修 bug）就另開 commit，見下方「發現問題」。

## 看到什麼，做什麼

| 看到 | 做法 |
| :--- | :--- |
| 一個 function 超過五件事 | 把行為搬到擁有資料的物件；不是切成一串只用一次的 `private` method |
| `private` function / method 只有一處使用 | inline 回去；參數都來自某個型別時，搬進那個型別 |
| 兩處相同的程式碼 | 資料的 method → 共用的 `private` method → 新物件，依序選（[architecture.md](architecture.md)） |
| 型別的 `private` method 超過五個 | 找出一起被讀寫的欄位，連同行為搬成一個有自己狀態的物件 |
| 用一種狀態欄位加很多 `switch` 分辨「現在是哪一種」 | 每一種一個型別，實作同一個介面 |
| 手動 `Unlock()` 散在多處 | 用 `defer Unlock()` 框住一段，鎖放開後才呼叫外部 |
| 是非參數、巢狀超過三層、超過五個參數 | 見 [naming.md](naming.md) 與 [architecture.md](architecture.md) |
| 同一個東西在兩處有兩個名字 | 選一個，先進 `.sdd/UL-MAP.md`，再全部改掉 |

新物件要**有自己的狀態或責任**才成立。只把 method 換個地方放、或只為了繞過檢查而存在的型別，不要開。

## 順序

1. **先有測試**：要動的行為沒有測試，先補，且在舊程式碼上是綠的。
2. **先搬行為，再改名字**，分成不同 commit。混在一起時，審查的人看不出行為有沒有變。
3. **一個 commit 一件事，每個都能編譯、測試是綠的。** 合併時不 squash。搬檔案的 commit 只搬不改，讓 `git diff -M` 看得出來。
4. 搬走或改名之後，把舊東西留下的註解、測試名稱、文件、`UL-MAP` 一起改掉，不留舊名。
5. 最後由**不同模型**的審查者確認行為沒變。

## 對外名稱

程式內部的名稱可以直接改。**從外面看得到的名稱**不能跟著改：

- HTTP 路由、查詢參數、JSON 欄位、助手工具的名稱與 schema
- 環境變數、日誌鍵
- 資料表、欄位、索引與 constraint 的名稱，以及存成 JSON 的內容（例：`BacktestRun.Request`）

**這次重構一個都不改**，讀起來不順的只列出來給 owner。Go 的欄位改名時，用 tag 把舊名稱釘住（`column:`、`json:`、
`constraint:`），`TableName()` 也不變；沒釘住就改名，GORM 會默默多開一個欄位。

日後 owner 同意改名時，舊名稱繼續有效：

- 說明、文件、錯誤文字與自家程式只用新名稱；舊名稱列在 `README.md`。
- 環境變數：新的優先，沒有才看舊的。
- JSON 欄位：**加一個新欄位**，兩個都填；前端與 `go-trading-mcp` 都改讀新的之後才拿掉舊的。
- 資料庫欄位：用 GORM migrator 改名並保留資料，不手寫 SQL。
- 用舊名稱的測試保留不動，它們證明舊名稱仍然有效；新名稱另外寫測試。

## 發現問題

重構途中發現的 bug **在同一份工作裡修掉**，不只列成清單：

- 每個修正是獨立的 `fix(...)` commit，附一個修正前會失敗的測試。
- 重現不出來的，說明試過什麼，不要憑猜測修。
- 不確定那是 bug 還是刻意的行為，先問。

## 完成的條件

`go build`、`go vet`、`golangci-lint run`、`go run ./tools/singleuse`、單元測試（含 `-race`）、資料庫測試（真的跑，不是 skip）
與驗收測試全部通過，而且沒有任何既有的預期值因為重構而改變。指令見 `CLAUDE.md` 的「Test commands」。搬檔案的
commit 再用 `go run ./tools/declarationdiff <搬之前> <搬之後>` 確認宣告的內容沒變。搬測試時，搬之前與之後的 `go test -list . ./...` 數量要一樣。`tools/singleuse/exceptions.go` 不因重構而變長，除非 owner 同意。
