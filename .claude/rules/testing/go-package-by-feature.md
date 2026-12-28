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
- Mock：`testify/mock`，由 mockery 產生（設定在 `.mockery.yml`），不手改；介面改了就跑 `make mock` 並一起 commit，CI 會檢查。
- **testify 的每個預期都要寫次數**：`Once()`、`Times(n)`，真的不限次數才用 `Maybe()`。不寫就是「幾次都可以」。順序有關係時用
  `mock.InOrder` 或 `NotBefore`；不該發生的呼叫就不寫預期，發生了測試會失敗。用 `NewMockXxx(t)` 建立。
- 寫法：**Table-Driven Tests** + `t.Run()` 子測試。每個子測試自己 new 一份 mock。

## 測試名稱

**`TestType_Behaviour`**：型別、一個底線、它做什麼。

- 型別是測試呼叫的公開 method 所屬的那一個，用現在的名字：`TestPasswordDomain_…`、`TestKCandleUseCase_…`、`TestWatchlistHandler_…`。
  `NewXxxDomain` 的測試算 `XxxDomain` 的。
- 底線後面說行為，不重複型別的名字：`TestTradableMarketsDomain_RefusesAMarketWithoutNamingTheBot`。
- 只測一個 function、沒有別的要說時，只寫它的名字：`TestAccessToken`。
- 測整個組裝根用 `TestRegisteredFeatures_…`；守著原始碼或已存資料的測試，以它守的東西命名：`TestImportLevels_…`、`TestStoredJson_…`。

## 檔案擺放

| 檔案 | 位置 | 說明 |
| :--- | :--- | :--- |
| 單元測試 `*_test.go` | 同 feature 資料夾，**同一個 package** | 例：`internal/telegramdelivery/usecase_test.go` |
| Mock `*_mock.go` | 同 feature 資料夾 | 例：`internal/telegramdelivery/repository_mock.go`。獨立成檔，給多個測試共用 |
| 組裝與路由的測試、跨 feature 的守門測試 | `cmd/server/*_test.go` | 用真的組裝根，不連資料庫 |
| 釘住已存 JSON 的測試與樣本 | `internal/infrastructure/postgres/`，樣本在 `testdata/stored/` | 樣本是已存的資料，不得改變 |
| 多個 feature 共用的準備程式 | `internal/testsupport/` | 小的直接複製一份，不為了三行開共用 |

`cmd/server/routes_test.go` 列出所有對外路由。只有刻意加或改路由時才動它的預期值；重構動到它就代表行為變了。

## 沒有資料庫測試

owner 決定不留需要 PostgreSQL 的測試與 AC 整合測試，所有測試都能離線跑，不需要 Docker。

- **代價**：SQL、migration、唯一索引、鎖與交易沒有任何測試驗證。改到它們時，自己對一個真的 PostgreSQL 確認，並寫在 PR 裡。
- 不用 SQLite 或手寫的假資料庫補這個洞：程式碼用到 `jsonb`、lateral join、資料庫鎖與序號，換一種資料庫驗不出來。
- 不必連線就能驗的照常測：entity 的 tag、名稱有沒有釘住、存成 JSON 的內容、資料庫錯誤的判讀。

## 跑測試

```bash
make test                                          # 全部的測試，含 -race
go test ./internal/infrastructure/yaegi/ -count=1  # 算式隔間：記憶體上限只在 Linux、不帶 -race 時驗得到
```

`livecheck` 這個 build tag 會呼叫真的行情來源，只手動跑，CI 不跑。

- **開發中只跑相關的測試**；全部的一輪在交出去之前跑一次，CI 會再跑一次。
- 搬移前後用 `go test -list . ./...` 比對測試數量：一個不少才算搬完。
- **測試絕不送出真的訂單或訊息。**

## 與共用規則的差異（本架構覆寫）

| 共用規則 | 本架構改成 |
| :--- | :--- |
| 測試用外部 `<pkg>_test` package（黑箱） | 測試與原始碼**同一個 package**，方便直接取用同目錄的 mock。只有會形成循環 import 的才放 `<feature>_test` |

同 package 只是為了方便取用，**仍然只呼叫公開 method、只驗業務結果**，不碰私有欄位。

## 範本

以 `telegramdelivery` 的「讀取推送設定」為例（節錄並簡化，實際程式碼見該資料夾）。

### `internal/telegramdelivery/repository.go`（節錄）

mock 不寫在這裡：在 `.mockery.yml` 列出這個 package，`make mock` 就替每個介面產生 `MockTelegramDeliveryRepository`
（介面名去掉 `I`，前面加 `Mock`）。

```go
package telegramdelivery

import "context"

// ITelegramDeliveryRepository keeps at most one delivery setting per user.
type ITelegramDeliveryRepository interface {
	// FindByUser returns ErrTelegramDeliveryNotConfigured when the user has none.
	FindByUser(ctx context.Context, userID uint) (TelegramDelivery, error)
}

// ISecretSealProxy seals a secret before it is stored.
type ISecretSealProxy interface {
	Seal(plaintext string) (string, error)
}

// IMessageDeliveryProxy sends one message a person can read.
type IMessageDeliveryProxy interface {
	Deliver(ctx context.Context, credential MessageDeliveryCredentialVo, message string) (DeliveryResultVo, error)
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
	"github.com/stretchr/testify/mock"
)

func TestTelegramDeliveryUseCase_ReadsTheDeliverySetting(t *testing.T) {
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
			repository := NewMockTelegramDeliveryRepository(t)
			repository.EXPECT().FindByUser(mock.Anything, uint(7)).Return(tt.stored, tt.findError).Once()

			// 2. 初始化 UseCase（外部依賴用 mock，內部純邏輯元件傳真實實例）
			useCase := NewTelegramDeliveryUseCase(repository, NewMockSecretSealProxy(t), NewMockMessageDeliveryProxy(t))

			// 3. 執行
			setting, err := useCase.GetSetting(context.Background(), 7)

			// 4. 驗證業務結果
			assert.ErrorIs(t, err, tt.expectedError)
			assert.Equal(t, tt.expectedSetting, setting)
		})
	}
}
```
