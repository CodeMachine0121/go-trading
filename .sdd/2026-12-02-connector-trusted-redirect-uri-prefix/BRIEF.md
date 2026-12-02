# 雲端外掛可信送回地址前綴（Connector Trusted Redirect URI Prefix）— Requirements Brief

## Goal

目前交易服務只接受兩種外掛送回地址：使用者自己這台電腦上的本機位址，以及營運者名單中**逐字相符**的雲端外掛加密位址（例如固定單一送回地址的桌面 AI 助手）。然而部分雲端外掛（例如 Gemini 桌面應用程式）會為每位使用者或每一次連接配發**共同前綴底下各自不同的送回地址**，無法事先逐一列在名單裡，導致動態登記時一律被拒。

這個切片讓營運者的可信送回地址名單除了逐字相符的固定位址外，也能宣告**加密協定的路徑前綴規則**，使採用動態子路徑的雲端外掛得以順利登記並完成外掛授權，同時守住既有安全界線：未受信任的網站、跨路徑跳脫與不同外掛之間冒用彼此送回地址，一律拒絕。

## Requirements

**可信送回地址名單支援前綴規則**

- 營運者的可信送回地址名單同時接受兩種項目：
  - **固定位址**：沿用既有規則，須與登記的送回地址逐字相符。
  - **路徑前綴規則**：以「路徑結尾加上星號」表示，允許該加密網站與該指定路徑底下任意合法的後續路徑登記。
- 路徑前綴規則本身必須嚴格合規，不符合者一律視為無效規則（不匹配任何地址）：
  - 必須使用加密協定、有明確主機名稱，且不得含帳號密碼、查詢字串或頁內位置。
  - 星號只能出現在結尾並緊接在路徑斜線之後，且星號之前必須至少有一段非空路徑（不得信任整個網域根目錄）。
  - 星號不得出現在中間或其他位置。
- 預設的可信送回地址名單除了既有的 Claude 雲端外掛固定位址外，另納入 Gemini 雲端外掛的標準路徑前綴規則，使開箱即可連線。

**以前綴規則查驗送回地址**

- 登記或查驗送回地址時，若命中某條合法路徑前綴規則，須同時滿足：
  - 使用加密協定，且主機名稱與連接埠須與前綴規則完全一致（不可多出不同連接埠）。
  - 前綴之後必須至少有一段非空的後續路徑（僅有前綴本身不算）。
  - 後續路徑不得包含查詢字串、頁內位置、反斜線、空白區段、相對跳脫（上一層或當前層）或經過編碼的斜線、反斜線與點號。
- 既有固定位址與本機位址的規則完全不變。

**登記後的送回地址仍嚴格綁定**

- 透過路徑前綴規則登記成功的雲端外掛，交易服務記下的是它**當次登記的完整送回地址**（而不是前綴規則本身）。
- 之後該外掛提出授權請求或以授權碼換授權時，送回地址仍須與它登記的那一個完整位址**一字不差**；同一前綴底下的其他位址一律拒絕，且絕不把使用者送往未登記的地址。
- 若營運者日後從可信送回地址名單中移除該前綴規則，既有待授權請求在允許或拒絕時也不再允許送回該位址。

## Examples (Specification by Example)

以下皆以營運者可信送回地址名單包含固定位址 `https://claude.ai/api/mcp/auth_callback` 與路徑前綴規則 `https://oauth-redirect.googleusercontent.com/r/*` 為例。

### Rule: 路徑前綴規則接受合法的動態子路徑，拒絕不安全或不合格的變體

| # | Given (only relevant data) | When | Then |
|---|---|---|---|
| 1 (happy) | 送回地址為前綴底下的單段識別路徑（如 `https://oauth-redirect.googleusercontent.com/r/user_bound_custom-mcp-abc123`） | 外掛登記 | 登記成功，拿到外掛代號 |
| 2 (happy) | 送回地址為前綴底下的多段乾淨子路徑（如 `https://oauth-redirect.googleusercontent.com/r/tenant-a/mcp-1`） | 外掛登記 | 登記成功，拿到外掛代號 |
| 3 (boundary) | 送回地址剛好只有前綴本身、後面沒有任何子路徑（`https://oauth-redirect.googleusercontent.com/r/`） | 外掛登記 | 登記被拒絕，理由是「送回地址不合格」 |
| 4 (exception) | 送回地址與前綴同主機但不同路徑（`https://oauth-redirect.googleusercontent.com/other/abc`） | 外掛登記 | 登記被拒絕，理由是「送回地址不合格」 |
| 5 (exception) | 送回地址帶著自訂連接埠（`https://oauth-redirect.googleusercontent.com:8443/r/abc`） | 外掛登記 | 登記被拒絕，理由是「送回地址不合格」 |
| 6 (exception) | 送回地址改用非加密協定（`http://oauth-redirect.googleusercontent.com/r/abc`） | 外掛登記 | 登記被拒絕，理由是「送回地址不合格」 |
| 7 (exception) | 送回地址在後續路徑夾帶查詢字串（`https://oauth-redirect.googleusercontent.com/r/abc?x=1`） | 外掛登記 | 登記被拒絕，理由是「送回地址不合格」 |
| 8 (exception) | 送回地址在後續路徑嘗試跳脫上一層（如 `.../r/../other` 或編碼後的 `.../r/%2e%2e/other`） | 外掛登記 | 登記被拒絕，理由是「送回地址不合格」 |
| 9 (exception) | 送回地址在後續路徑含空白區段、尾端斜線、反斜線或編碼斜線（如 `.../r/a//b`、`.../r/abc/`、`.../r/a%2fb`） | 外掛登記 | 登記被拒絕，理由是「送回地址不合格」 |

### Rule: 營運者名單中不合格的前綴規則一律失效

| # | Given (only relevant data) | When | Then |
|---|---|---|---|
| 1 (boundary) | 名單中寫了整個網域根目錄的前綴規則（`https://oauth-redirect.googleusercontent.com/*`） | 以該網域下任一位址登記 | 登記被拒絕，理由是「送回地址不合格」 |
| 2 (exception) | 名單中寫了非加密協定的前綴規則（`http://example.com/r/*`） | 以該前綴下的位址登記 | 登記被拒絕，理由是「送回地址不合格」 |
| 3 (exception) | 名單中星號不在斜線之後或在路徑中間（如 `https://example.com/r*` 或 `https://example.com/*/cb`） | 以看似相符的位址登記 | 登記被拒絕，理由是「送回地址不合格」 |

### Rule: 登記後授權與換授權仍嚴格綁定原登記的完整地址

| # | Given (only relevant data) | When | Then |
|---|---|---|---|
| 1 (happy) | 外掛已登記 `https://oauth-redirect.googleusercontent.com/r/connector-a` | 以相同完整位址請求授權 | 照常記下待授權請求並送到網頁授權頁 |
| 2 (exception) | 外掛已登記 `https://oauth-redirect.googleusercontent.com/r/connector-a` | 改以同一前綴底下的另一個位址 `https://oauth-redirect.googleusercontent.com/r/connector-b` 請求授權 | 直接拒絕（送回地址不合格），絕不把使用者送往任何地方 |
| 3 (exception) | 已建立送回地址為 `https://oauth-redirect.googleusercontent.com/r/connector-a` 的待授權請求，但營運者隨後從名單移除該前綴規則 | 使用者在網頁上允許或拒絕 | 拒絕送回（送回地址不合格） |

### Rule: 既有固定位址與本機位址規則維持不變

| # | Given (only relevant data) | When | Then |
|---|---|---|---|
| 1 (happy) | 固定位址 `https://claude.ai/api/mcp/auth_callback` | 外掛登記 | 登記成功 |
| 2 (exception) | 固定位址多了一段路徑（`https://claude.ai/api/mcp/auth_callback/extra`） | 外掛登記 | 登記被拒絕，理由是「送回地址不合格」 |
| 3 (happy) | 本機非加密位址（任意連接埠） | 外掛登記與請求授權 | 沿用既有本機規則（登記成功、請求授權時忽略連接埠） |

## Out of Scope

- 不允許營運者以外的人自助新增可信送回地址，也不提供管理畫面。
- 不支援「需要外掛祕密」的外掛登記方式（外掛仍維持無祕密＋一次性挑戰）。
- 不開放任意未列名的公開網站自動登記。
- 不更動外掛伺服器的工具清單或工具結構（屬另一專案）。

## Open Decisions

- 無。所有決策依 OAuth 2.1 安全最佳實務與既有外掛授權設計自行拍板（見 Context / Background）。

## Context / Background

- 觸發情境：使用者在 Gemini 桌面應用程式透過雲端外掛連線至交易服務的外掛伺服器，動態登記時送出 `https://oauth-redirect.googleusercontent.com/r/user_bound_custom-mcp-<隨機識別>`，因既有可信名單僅支援逐字比對而被拒絕。
- 依最佳實務採用的設計決策：
  1. **沿用單一可信送回地址名單**：不另開第二組名單，在同一份名單中以結尾「斜線加星號」明確區分路徑前綴規則與固定位址，避免誤把一般結尾斜線當成前綴，也不增加營運部署設定負擔。
  2. **禁止整域信任與路徑跳脫**：前綴規則至少須指定一層路徑，並嚴格禁止查詢字串、相對跳脫、空白區段與編碼斜線／點號，防止開放式轉址攻擊。
  3. **預設名單納入 Gemini 雲端外掛前綴**：與既有 Claude 雲端外掛固定位址並列為預設值，開箱即用，營運者仍可透過名單覆寫。
  4. **登記後維持精確綁定**：前綴規則只放寬「誰可以登記與是否仍在信任範圍內」，不放寬同一外掛在授權請求時的比對——每個外掛仍只能送回自己當初登記的那一個完整位址。
