# 雲端外掛可信送回地址前綴 — Architecture Design

**Status:** Confirmed（依最佳實務與既有外掛授權架構自行拍板，未另行詢問）
**Source PRD:** `.sdd/2026-12-02-connector-trusted-redirect-uri-prefix/PRD.md`
**Tech context:** Go · Gin · GORM (Postgres) · Clean / Onion Architecture（`.claude/rules/`）

---

## 1. Design Goal & Guiding Principle

- **In one sentence:** 擴充 `ConnectorRedirectUriDomain` 使營運者的 `CONNECTOR_TRUSTED_REDIRECT_URIS` 同時支援逐字相符的 HTTPS 固定位址與以 `/*` 結尾的 HTTPS 路徑前綴規則，並將 Gemini 雲端外掛前綴 `https://oauth-redirect.googleusercontent.com/r/*` 納入預設名單。
- **Guiding principle:** **維持 `ConnectorRedirectUriDomain` 為深度模組（deep module）**——所有「固定位址 vs 路徑前綴規則」的解析、前綴規則合法性驗證、路徑跳脫與編碼防禦全部封裝在 `NewConnectorRedirectUriDomain(rawAddress, trustedRedirectUris)` 之內；既有的三個呼叫點（外掛登記、授權請求比對、待授權請求允許／拒絕送回）與 service／controller 介面完全不變。

---

## 2. Change Scope

| Area | Action | What / Why |
| :--- | :--- | :--- |
| `internal/domain/models/domains/connector_redirect_uri_domain.go` | **Modify** | 在 `NewConnectorRedirectUriDomain` 的 HTTPS 信任判定中，於既有固定位址逐字比對之外，新增 `/*` 路徑前綴規則解析與嚴格防跳脫比對 |
| `internal/config/application_config.go` | **Modify** | `CONNECTOR_TRUSTED_REDIRECT_URIS` 預設值新增 `"https://oauth-redirect.googleusercontent.com/r/*"` |
| `internal/domain/models/vo/connector_authorization_policy_vo.go` | **Modify** | 更新 `TrustedRedirectUris` 欄位註解，說明支援固定位址與 `/*` 路徑前綴規則 |
| `.env.example`、`README.md` | **Modify** | 更新 `CONNECTOR_TRUSTED_REDIRECT_URIS` 預設值與語法／安全說明 |
| `internal/domain/models/domains/tests/connector_authorization_domain_test.go` | **Modify** | 補齊路徑前綴規則（合法、邊界、跳脫／編碼拒絕、無效前綴規則、登記後精確比對、移除前綴後待授權請求拒送）測試 |
| `internal/config/tests/application_config_test.go` | **Modify** | 更新 `CONNECTOR_TRUSTED_REDIRECT_URIS` 預設值斷言 |
| `ConnectorClientRegistrationDomain`、`ConnectorClientDomain`、`ConnectorAuthorizationRequestDomain` | **Not touched** | 三者皆已統一透過 `NewConnectorRedirectUriDomain` 驗址；且 `ConnectorRedirectUriDomain.Matches` 對非本機位址本就採逐字比對，天然滿足 US-03 精確綁定 |
| `ConnectorAuthorizationService`、`ConnectorAuthorizationApplication`、`ConnectorAuthorizationController` | **Not touched** | 傳遞 `TrustedRedirectUris` 與錯誤對映（`ErrConnectorRedirectUriInvalid` → 400 `invalid_redirect_uri`、`ErrConnectorRedirectUriNotRegistered` → 400 `invalid_request`）已完全覆蓋 |
| Entities / Repositories / DB Schema | **Not touched** | `ConnectorClient.RedirectUris` 仍存登記當下的完整位址字串，無須變更資料結構 |

---

## 3. New Classes / Modules

無新增對外型別或模組。既有 `ConnectorRedirectUriDomain` 已是「判定與比對外掛送回地址」的唯一歸屬；另拆對外類別只會造成淺模組與多餘轉手。

在 `connector_redirect_uri_domain.go` 內部，將「一條路徑前綴規則的解析與比對」收斂為具明確語意的封裝（例如不匯出之 `trustedRedirectUriPrefix` 值型別，提供 `matches(address *url.URL, rawAddress string) bool`），讓規則驗證與路徑段落防禦集中在一處，不散落在 `NewConnectorRedirectUriDomain` 的多層巢狀條件中。

### 核心判定規則（`connector_redirect_uri_domain.go` 內部）

1. **規則分派**：對 `trustedRedirectUris` 每一項 `entry`：
   - 若 `entry` 不含 `*`：維持既有逐字比對（`entry == rawAddress`，且 `address.Scheme` 不分大小寫為 `https`）。
   - 若 `entry` 含 `*`：僅接受「結尾為 `/*` 且其他位置無 `*`」的格式；任何其他含 `*` 寫法一律視為無效規則（不匹配）。
2. **前綴規則本身驗證**（將 `entry` 去掉尾端 `*` 後得 `prefixRaw`，以 `url.Parse` 解析為 `prefixUrl`）：
   - `prefixUrl.Scheme` 不分大小寫為 `https`（拒 `http`）。
   - `prefixUrl.Host` 非空（拒無主機）。
   - 無 `User`、無 `RawQuery`、無 `Fragment`、原字串不含 `?` 與 `#`。
   - `prefixUrl.EscapedPath()` 必須以 `/` 結尾、不等於 `/`（禁止整域 `https://host/*`），且去掉頭尾 `/` 後的每一段路徑皆非空、不為 `.` 或 `..`、不含 `\` 或編碼後的 `/`／`\`／`.`。
3. **待驗位址比對**（`address` 已通過 `NewConnectorRedirectUriDomain` 的長度 ≤ 2048、無 `User`、無 `Fragment`／`#` 檢查）：
   - `address.Scheme` 不分大小寫為 `https`。
   - `address.RawQuery == ""` 且原字串不含 `?`（前綴比對不允許夾帶查詢字串）。
   - 主機與連接埠比對：`strings.EqualFold(address.Hostname(), prefixUrl.Hostname()) && address.Port() == prefixUrl.Port()`（阻擋額外 port 如 `:8443`）。
   - 路徑前綴比對：`rawPath := address.EscapedPath()` 須以 `prefixUrl.EscapedPath()` 開頭，且剩餘 `suffix` 非空（阻擋僅有 `/r/`）。
   - 後續路徑 `suffix` 安全檢查：
     - 原字串不得含 `\`，且不分大小寫不得含 `%2f`、`%5c`、`%2e`。
     - 以 `/` 分割後，每一段皆不得為空（阻擋 `a//b` 與尾端斜線 `abc/`）、不得為 `.` 或 `..`；經 `url.PathUnescape` 後亦不得為 `.`、`..` 或含 `/`、`\`。

---

## 4. Modified Components

| Component | Current role | Change needed |
| :--- | :--- | :--- |
| `domains.ConnectorRedirectUriDomain` (`NewConnectorRedirectUriDomain`) | 接受本機 `http` 與 `trustedRedirectUris` 逐字相符的 `https` 位址 | 擴充 `https` 判定：支援固定位址逐字比對與 `/*` 路徑前綴規則（含嚴格規則驗證與路徑防跳脫）；既有 `Matches`（非 loopback 逐字比對）與 `WithParameters` 維持不變 |
| `config.Load` (`ConnectorAuthorization.TrustedRedirectUris`) | 預設僅列 `claude.ai` 與 `claude.com` 兩個固定位址 | 預設陣列加入 `"https://oauth-redirect.googleusercontent.com/r/*"` |
| `vo.ConnectorAuthorizationPolicyVo` | 攜帶 `TrustedRedirectUris` | 更新註解反映支援 `/*` 路徑前綴規則 |
| `.env.example`、`README.md` | 說明 `CONNECTOR_TRUSTED_REDIRECT_URIS` | 更新預設值與固定位址／`/*` 前綴規則說明 |

---

## 5. Component Relationships

```mermaid
flowchart TD
    Cfg[config.Load\nCONNECTOR_TRUSTED_REDIRECT_URIS] --> Policy[ConnectorAuthorizationPolicyVo]
    Policy --> Svc[ConnectorAuthorizationService]
    Svc --> Reg[ConnectorClientRegistrationDomain]
    Svc --> Client[ConnectorClientDomain]
    Svc --> Req[ConnectorAuthorizationRequestDomain]
    Reg --> Uri[ConnectorRedirectUriDomain\nexact + trusted prefix]
    Client --> Uri
    Req --> Uri
```

---

## 6. Extensibility & Handoff Notes

- **Most likely next requirement:** 未來支援其他雲端 AI 平台（例如新的代管 MCP client 路徑前綴）或移除特定平台前綴。
- **Where it lands:** 直接調整環境變數 `CONNECTOR_TRUSTED_REDIRECT_URIS`（或 `config.Load` 的預設切片），**完全不需改動任何 domain、service 或 controller 程式碼**。
- **How to add it:** 在 `CONNECTOR_TRUSTED_REDIRECT_URIS` 逗號分隔清單中加上固定位址或 `https://<host>/<prefix>/*` 即可。
- **Next likely requirement（若未來需要更細的規則，例如單段 vs 多段限制或查詢參數白名單）：** 由於前綴解析與比對已集中在 `connector_redirect_uri_domain.go` 的規則型別內，只需擴充該型別的解析與 `matches` 行為，所有呼叫者不受影響。
- **Patterns applied & why:** 深度模組封裝（Deep Module）——沿用既有 `ConnectorRedirectUriDomain` 單一入口吸收所有信任與安全規則，避免在註冊、授權、送回三個流程重複判斷。
- **Do not hardcode:** 不得在 domain 層寫死 `oauth-redirect.googleusercontent.com` 或 `claude.ai`；所有可信位址與前綴一律經由 `ConnectorAuthorizationPolicyVo.TrustedRedirectUris` 注入。
- **Known debt / deferred:** `TrustedRedirectUris` 每次呼叫時以 slice 傳入並即席解析（名單通常僅數筆，成本可忽略）；若未來名單擴大到數百筆，可在 `ConnectorAuthorizationPolicyVo` 啟動時預先編譯規則切片。

---

## 7. Traceability

| PRD Scenario | Fulfilled by |
| :--- | :--- |
| US-01 符合路徑前綴規則的單段子路徑登記成功 | `ConnectorRedirectUriDomain`（`NewConnectorRedirectUriDomain` 前綴比對）+ `ConnectorClientRegistrationDomain` |
| US-01 符合路徑前綴規則的多段乾淨子路徑登記成功 | `ConnectorRedirectUriDomain`（多段非空乾淨段落皆放行） |
| US-01 只有前綴本身而無後續子路徑時拒絕登記 | `ConnectorRedirectUriDomain`（`suffix == ""` 拒絕 → `ErrConnectorRedirectUriInvalid`） |
| US-01 同主機但不同路徑拒絕登記 | `ConnectorRedirectUriDomain`（路徑前綴不符 → `ErrConnectorRedirectUriInvalid`） |
| US-01 夾帶不同連接埠拒絕登記 | `ConnectorRedirectUriDomain`（`Port()` 不符 → `ErrConnectorRedirectUriInvalid`） |
| US-01 改用非加密協定拒絕登記 | `ConnectorRedirectUriDomain`（非 `https` → `ErrConnectorRedirectUriInvalid`） |
| US-01 路徑前綴配對的位址夾帶查詢字串拒絕登記 | `ConnectorRedirectUriDomain`（`RawQuery != ""` 或含 `?` → `ErrConnectorRedirectUriInvalid`） |
| US-01 後續路徑含相對跳脫或編碼點號拒絕登記 | `ConnectorRedirectUriDomain`（拒絕 `.`、`..`、`%2e` → `ErrConnectorRedirectUriInvalid`） |
| US-01 後續路徑含空白區段、尾端斜線、反斜線或編碼斜線拒絕登記 | `ConnectorRedirectUriDomain`（拒絕空段落、`\`、`%2f`、`%5c` → `ErrConnectorRedirectUriInvalid`） |
| US-02 信任整個網域根目錄的前綴規則一律無效 | `ConnectorRedirectUriDomain`（前綴路徑為 `/` 時忽略規則 → `ErrConnectorRedirectUriInvalid`） |
| US-02 非加密協定的前綴規則一律無效 | `ConnectorRedirectUriDomain`（前綴非 `https` 時忽略規則 → `ErrConnectorRedirectUriInvalid`） |
| US-02 星號未緊接在結尾斜線之後或位於中間的規則一律無效 | `ConnectorRedirectUriDomain`（僅接受尾端唯一 `/*`，其餘含 `*` 規則忽略 → `ErrConnectorRedirectUriInvalid`） |
| US-03 以原登記的完整位址請求外掛授權成功 | `ConnectorClientDomain.RegisteredRedirectUri` + `ConnectorRedirectUriDomain.Matches`（非本機逐字相符） |
| US-03 以同一前綴底下的其他位址請求外掛授權直接拒絕 | `ConnectorClientDomain.RegisteredRedirectUri` + `ConnectorRedirectUriDomain.Matches` → `ErrConnectorRedirectUriNotRegistered`（不送回） |
| US-03 營運者移除前綴規則後，既有待授權請求不得再送回該位址 | `ConnectorAuthorizationRequestDomain.ApprovalRedirect` / `DenialRedirect` 重驗 `NewConnectorRedirectUriDomain` → `ErrConnectorRedirectUriInvalid` |
| US-04 固定位址逐字相符時登記成功 | `ConnectorRedirectUriDomain`（無 `*` 項目維持逐字比對） |
| US-04 固定位址多出額外路徑時拒絕登記 | `ConnectorRedirectUriDomain`（無 `*` 項目逐字比對失敗 → `ErrConnectorRedirectUriInvalid`） |
| US-04 本機非加密位址維持既有規則 | `ConnectorRedirectUriDomain`（`loopback` 分支與 `Matches` 忽略連接埠維持不變） |
| US-04 未覆寫可信送回地址名單時預設包含 Gemini 前綴與 Claude 固定位址 | `config.Load`（`CONNECTOR_TRUSTED_REDIRECT_URIS` 預設值） |

---

## 8. Risks & Open Decisions

- **Risks / trade-offs:**
  - 前綴規則不允許夾帶查詢字串（`?`）：依 OAuth 2.1 最佳實務，動態子路徑回呼不應依賴查詢參數，若未來確實出現需要固定查詢參數的平台，改走固定位址或另案擴充。
  - 若正式環境已有手動設定 `CONNECTOR_TRUSTED_REDIRECT_URIS` 環境變數，部署本變更時需將 `https://oauth-redirect.googleusercontent.com/r/*` 補進該環境變數（`README.md` 與 PR 說明需特別註記）。
- **Open decisions (for implementation):** 無。
