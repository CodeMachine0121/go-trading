# Testing — Go Package-by-Feature

> 先讀 [../testing.md](../testing.md) 的共用原則。本檔只寫這個架構特有的部分。
> 架構本身見 [../architecture/go-package-by-feature.md](../architecture/go-package-by-feature.md)。

## 測試重心

- **重兵部署在 `UseCase` 層**：正常流程（happy path）與邊界錯誤（edge cases）都要測。
- **Domain Model（`domain.go`）直接單元測試**：不需要 mock，給輸入、驗結果。
- 顆粒度是**元件級（component-level）**：
  - 對外依賴（`Repository` / `Proxy`）→ **mock**，模擬各種回應與錯誤。
  - 內部無狀態業務元件 → **真實實例**直接注入。

## 工具

- 斷言：`github.com/stretchr/testify` 的 `assert` / `require`。
- Mock：由工具產生，不手改；介面改了就跑 `make mock` 並一起 commit，CI 會檢查。正在從 gomock 逐一改成 `testify/mock` + mockery，
  兩種暫時並存，但**一個 package 的 mock 只有一種**：`.mockery.yml` 裡 `all: true` 的由 mockery 產生，其餘由 `repository.go` 的
  `go:generate` 產生。
- **testify 的每個預期都要寫次數**：`Once()`、`Times(n)`，真的不限次數才用 `Maybe()`。不寫就是「幾次都可以」。順序有關係時用
  `mock.InOrder` 或 `NotBefore`；不該發生的呼叫就不寫預期，發生了測試會失敗。用 `NewMockXxx(t)` 建立。
- 寫法：**Table-Driven Tests** + `t.Run()` 子測試。每個子測試自己 new 一份 mock。

## 檔案擺放

| 檔案 | 位置 | 說明 |
| :--- | :--- | :--- |
| 單元測試 `*_test.go` | 同 feature 資料夾，**同一個 package** | 例：`internal/telegramdelivery/usecase_test.go` |
| Mock `*_mock.go` | 同 feature 資料夾 | 例：`internal/telegramdelivery/repository_mock.go`。獨立成檔，給多個測試共用 |
| 資料庫測試 | `internal/infrastructure/postgres/`，與 Repository 實作同一個 package | 對真的 PostgreSQL 跑，見下一節 |
| 組裝與路由的測試、跨 feature 的守門測試 | `cmd/server/*_test.go` | 用真的組裝根，不連資料庫 |
| 釘住已存 JSON 的測試與樣本 | `internal/infrastructure/postgres/`，樣本在 `testdata/stored/` | 樣本是已存的資料，不得改變 |
| 多個 feature 共用的準備程式 | `internal/testsupport/` | 小的直接複製一份，不為了三行開共用 |
| AC 整合測試 | `test/acceptance/`，檔首 `//go:build acceptance` | 由 ac-agent 擁有。一個 Gherkin scenario 對應一個子測試，以 scenario 命名 |

`cmd/server/routes_test.go` 列出所有對外路由。**整個重構期間它的預期值不得改變**，搬移的 PR 動到它就代表行為變了。

## 資料庫測試

- 對**真的 PostgreSQL** 跑，不用 SQLite：程式碼用到 `jsonb`、lateral join、資料庫鎖與序號。
- 位址由 `TEST_POSTGRES_DSN` 給。**資料庫名稱必須以 `_test` 結尾**，因為測試每次都會清空資料表；不是的話測試直接失敗。
- 沒設 `TEST_POSTGRES_DSN` 時會 skip，所以本機 `make test` 綠**不代表**資料庫測試過了，`make test-storage` 才是。
  CI 遇到 skip 視為失敗。
- 每個測試都會清空資料表，所以同一個資料庫一次只能跑一輪，也不能分給幾個程序同時跑。

## 幾套測試分開跑

```bash
make test                                             # 單元測試（含 -race）；沒設 TEST_POSTGRES_DSN 時資料庫測試會 skip
TEST_POSTGRES_DSN="host=localhost port=55433 user=postgres password=testpass dbname=go_trading_test sslmode=disable" \
  make test-storage                                   # 連同資料庫測試
go test ./internal/infrastructure/yaegi/ -count=1  # 算式隔間：記憶體上限只在 Linux、不帶 -race 時驗得到
go test -tags acceptance ./test/acceptance/           # AC 整合測試；沒設 TEST_POSTGRES_DSN 時會 skip
```

怎麼開一個丟棄式的 PostgreSQL 見 [README.md](../../../README.md) 的「資料庫測試」。
`livecheck` 這個 build tag 會呼叫真的行情來源，只手動跑，CI 不跑。

- **開發中只跑相關的測試**；全部的一輪在交出去之前跑一次，CI 會再跑一次。
- 搬移前後用 `go test -list . ./...` 比對測試數量：一個不少才算搬完。

AC 測試的規則：

- **從外部驅動**：測試把 `cmd/server` 與 `cmd/migrate` 編譯成程式執行，只透過 HTTP 呼叫，不 import `internal/`。
- **DB 用真的 PostgreSQL**，規則同「資料庫測試」；schema 由 `cmd/migrate` 建立。
  每個測試用自己的一份資料庫，跑完就刪，`TEST_POSTGRES_DSN` 指到的那一個不會被改動。
- 不 mock 自家程式碼；只有真正的第三方外部服務（交易所、行情來源、Claude、Telegram）由測試內的 HTTP server
  扮演，用環境變數指過去；沒人預期的請求會讓測試失敗。
  **測試絕不送出真的訂單或訊息。**
- 啟動的 server、背景 job 與算式隔間一律在 `t.Cleanup` 收掉，不留殘留程序。
- 既有功能的回答整份記在 `testdata/*.golden.txt`。`UPDATE_GOLDEN=1` 會重寫，**只在加了新步驟時用**；重構期間不得改變。

## 與共用規則的差異（本架構覆寫）

| 共用規則 | 本架構改成 |
| :--- | :--- |
| 整合 / E2E 測試放 `test/` | AC 整合測試放 `test/acceptance/` 並用 build tag 隔離，與單元測試分開執行 |
| 測試用外部 `<pkg>_test` package（黑箱） | 測試與原始碼**同一個 package**，方便直接取用同目錄的 mock |
| mock 用 testify/mock | Phase 7 之前用 gomock，由 `mockgen` 產生。之後改 testify/mock，手動建立的必須嵌入 `mock.Mock`、方法內只呼叫 `m.Called(...)` |
| 不寫 benchmark | 不變。`indicator_calculation_reads_test.go` 現有的一個是待清掉的舊帳，不是範例 |

同 package 只是為了方便取用，**仍然只呼叫公開 method、只驗業務結果**，不碰私有欄位。

## 範本

以 `telegramdelivery` 的「讀取推送設定」為例。這是**搬完之後的樣子**，該資料夾現在還不存在。

### `internal/telegramdelivery/repository.go`（節錄）

`-mock_names` 讓 mock 叫 `MockTelegramDeliveryRepository`（介面名去掉 `I`），一個介面一項，用逗號分開；
`-self_package` 避免產生的檔案 import 自己。

```go
package telegramdelivery

import "context"

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=telegramdelivery -self_package=github.com/CodeMachine0121/go-trading/internal/telegramdelivery -mock_names=ITelegramDeliveryRepository=MockTelegramDeliveryRepository,ISecretSealProxy=MockSecretSealProxy

// ITelegramDeliveryRepository keeps at most one delivery setting per user.
type ITelegramDeliveryRepository interface {
	// FindOneByUser returns ErrTelegramDeliveryNotConfigured when the user has none.
	FindOneByUser(ctx context.Context, userID uint) (TelegramDelivery, error)
}

// ISecretSealProxy seals a secret before it is stored.
type ISecretSealProxy interface {
	Seal(secret string) (string, error)
}
```

### `internal/telegramdelivery/usecase_test.go`

```go
package telegramdelivery

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
)

func TestTelegramDeliveryUseCase_GetDeliverySetting(t *testing.T) {
	errDatabaseUnreachable := errors.New("database unreachable")

	tests := []struct {
		name            string
		stored          TelegramDelivery
		findError       error
		expectedSetting TelegramDeliveryDto
		expectedError   error
	}{
		{
			name:            "Success: the stored setting is reported as configured",
			stored:          TelegramDelivery{UserID: 7, SealedBotToken: "sealed"},
			expectedSetting: TelegramDeliveryDto{Configured: true},
		},
		{
			name:            "Success: no setting is an answer, not an error",
			findError:       ErrTelegramDeliveryNotConfigured,
			expectedSetting: TelegramDeliveryDto{Configured: false},
		},
		{
			name:          "Fail: the setting cannot be read",
			findError:     errDatabaseUnreachable,
			expectedError: errDatabaseUnreachable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// 1. 每個子測試自己 new mock，並設定預期行為；沒被呼叫到的預期會在測試結束時失敗
			controller := gomock.NewController(t)
			repository := NewMockTelegramDeliveryRepository(controller)
			repository.EXPECT().FindOneByUser(gomock.Any(), uint(7)).Return(tt.stored, tt.findError)

			// 2. 初始化 UseCase（外部依賴用 mock，內部純邏輯元件傳真實實例）
			useCase := NewTelegramDeliveryUseCase(repository, NewMockSecretSealProxy(controller))

			// 3. 執行
			setting, err := useCase.GetDeliverySetting(context.Background(), 7)

			// 4. 驗證業務結果
			assert.ErrorIs(t, err, tt.expectedError)
			assert.Equal(t, tt.expectedSetting, setting)
		})
	}
}
```
