# Product Requirements Document (PRD) — 雲端外掛可信送回地址前綴

**Status:** Finalized
**Version:** v1.0
**Owner:** James Hsueh
**Stakeholders:** 交易服務、外掛伺服器、雲端 AI 助手（Claude、Gemini 等）

---

## 1. Background & Goal (Why & Goal)

- **Problem Statement:** 既有可信送回地址名單只接受逐字相符的固定加密位址。像 Gemini 桌面應用程式這類雲端外掛，會為每次連接在固定路徑前綴下產生各自獨立的送回地址，無法逐一事先列入名單，導致使用者在連結外掛時於外掛登記階段一律被拒。
- **Expected Outcome:**
  - 營運者可在同一份可信送回地址名單中同時設定「固定位址」與「路徑前綴規則」，讓採用動態子路徑的雲端外掛完成外掛登記與外掛授權。
  - 預設名單即涵蓋 Claude 與 Gemini 的標準雲端外掛送回地址，無須額外手動設定即可連線。
  - 所有安全界線維持不變：未列名網站、整域萬用規則、路徑跳脫與不同外掛間跨位址冒用一律被拒。
- **Out of Scope:**
  - 營運者以外的自助新增可信名單功能或管理畫面。
  - 支援以外掛祕密證明身分的外掛登記。
  - 開放未列名的公開網站自由登記。
  - 外掛伺服器本身的工具結構與能力調整。

---

## 2. User Personas

- **使用者**：已註冊並開通的交易服務使用者，在 Gemini 桌面應用程式等雲端 AI 助手中連結交易服務外掛，並於瀏覽器完成授權。
- **雲端外掛**：由雲端服務代管回呼位址的 AI 助手，可能使用單一固定送回地址，或在同一路徑前綴下配發個別識別子路徑。
- **營運者**：透過系統設定維護可信送回地址名單。

---

## 3. User Stories & Acceptance Criteria

### US-01 — 雲端外掛以可信路徑前綴完成外掛登記 [priority: P0]
**As a** 雲端外掛, **I want** 以符合營運者可信路徑前綴規則的動態送回地址完成外掛登記, **so that** 我能在不預先逐一報備每個連接識別碼的情況下取得外掛代號。

```gherkin
Scenario: 符合路徑前綴規則的單段子路徑登記成功
  Given 可信送回地址名單包含路徑前綴規則「https://oauth-redirect.googleusercontent.com/r/*」
  When 外掛以送回地址「https://oauth-redirect.googleusercontent.com/r/user_bound_custom-mcp-abc123」進行外掛登記
  Then 登記成功，外掛拿到一個新的外掛代號

Scenario: 符合路徑前綴規則的多段乾淨子路徑登記成功
  Given 可信送回地址名單包含路徑前綴規則「https://oauth-redirect.googleusercontent.com/r/*」
  When 外掛以送回地址「https://oauth-redirect.googleusercontent.com/r/tenant-a/mcp-1」進行外掛登記
  Then 登記成功，外掛拿到一個新的外掛代號

Scenario: 只有前綴本身而無後續子路徑時拒絕登記
  Given 可信送回地址名單包含路徑前綴規則「https://oauth-redirect.googleusercontent.com/r/*」
  When 外掛以送回地址「https://oauth-redirect.googleusercontent.com/r/」進行外掛登記
  Then 登記被拒絕，理由是「送回地址不合格」

Scenario: 同主機但不同路徑拒絕登記
  Given 可信送回地址名單包含路徑前綴規則「https://oauth-redirect.googleusercontent.com/r/*」
  When 外掛以送回地址「https://oauth-redirect.googleusercontent.com/other/abc」進行外掛登記
  Then 登記被拒絕，理由是「送回地址不合格」

Scenario: 夾帶不同連接埠拒絕登記
  Given 可信送回地址名單包含路徑前綴規則「https://oauth-redirect.googleusercontent.com/r/*」
  When 外掛以送回地址「https://oauth-redirect.googleusercontent.com:8443/r/abc」進行外掛登記
  Then 登記被拒絕，理由是「送回地址不合格」

Scenario: 改用非加密協定拒絕登記
  Given 可信送回地址名單包含路徑前綴規則「https://oauth-redirect.googleusercontent.com/r/*」
  When 外掛以送回地址「http://oauth-redirect.googleusercontent.com/r/abc」進行外掛登記
  Then 登記被拒絕，理由是「送回地址不合格」

Scenario: 路徑前綴配對的位址夾帶查詢字串拒絕登記
  Given 可信送回地址名單包含路徑前綴規則「https://oauth-redirect.googleusercontent.com/r/*」
  When 外掛以送回地址「https://oauth-redirect.googleusercontent.com/r/abc?x=1」進行外掛登記
  Then 登記被拒絕，理由是「送回地址不合格」

Scenario: 後續路徑含相對跳脫或編碼點號拒絕登記
  Given 可信送回地址名單包含路徑前綴規則「https://oauth-redirect.googleusercontent.com/r/*」
  When 外掛以含相對跳脫或編碼點號的送回地址（如「https://oauth-redirect.googleusercontent.com/r/../other」或「https://oauth-redirect.googleusercontent.com/r/%2e%2e/other」）進行外掛登記
  Then 登記被拒絕，理由是「送回地址不合格」

Scenario: 後續路徑含空白區段、尾端斜線、反斜線或編碼斜線拒絕登記
  Given 可信送回地址名單包含路徑前綴規則「https://oauth-redirect.googleusercontent.com/r/*」
  When 外掛以含空白區段、尾端斜線、反斜線或編碼斜線的送回地址（如「.../r/a//b」、「.../r/abc/」或「.../r/a%2fb」）進行外掛登記
  Then 登記被拒絕，理由是「送回地址不合格」
```

### US-02 — 拒絕不合格的路徑前綴規則 [priority: P0]
**As a** 營運者, **I want** 系統忽略可信送回地址名單中過度寬鬆或格式不合格的前綴規則, **so that** 設定疏失不會意外信任整個網域或不加密的公開網站。

```gherkin
Scenario: 信任整個網域根目錄的前綴規則一律無效
  Given 可信送回地址名單包含「https://oauth-redirect.googleusercontent.com/*」
  When 外掛以「https://oauth-redirect.googleusercontent.com/r/abc」進行外掛登記
  Then 登記被拒絕，理由是「送回地址不合格」

Scenario: 非加密協定的前綴規則一律無效
  Given 可信送回地址名單包含「http://example.com/r/*」
  When 外掛以「http://example.com/r/abc」進行外掛登記
  Then 登記被拒絕，理由是「送回地址不合格」

Scenario: 星號未緊接在結尾斜線之後或位於中間的規則一律無效
  Given 可信送回地址名單包含「https://example.com/r*」或「https://example.com/*/cb」
  When 外掛以「https://example.com/r/abc」或「https://example.com/a/cb」進行外掛登記
  Then 登記被拒絕，理由是「送回地址不合格」
```

### US-03 — 登記後授權請求與送回仍嚴格綁定原位址並受現行名單約束 [priority: P0]
**As a** 使用者, **I want** 已登記的雲端外掛只能把授權送回它自己當初登記的那一個完整位址，且名單撤除後立刻失效, **so that** 不同外掛或失效前綴無法攔截我的授權碼。

```gherkin
Scenario: 以原登記的完整位址請求外掛授權成功
  Given 一個已透過路徑前綴規則登記送回地址「https://oauth-redirect.googleusercontent.com/r/connector-a」的外掛
  When 它以相同完整送回地址、有效挑戰與對象服務請求外掛授權
  Then 系統記下一筆 10 分鐘內有效的待授權請求，並將使用者送往網頁公開網址下的外掛授權頁

Scenario: 以同一前綴底下的其他位址請求外掛授權直接拒絕
  Given 一個已透過路徑前綴規則登記送回地址「https://oauth-redirect.googleusercontent.com/r/connector-a」的外掛
  When 它改以「https://oauth-redirect.googleusercontent.com/r/connector-b」請求外掛授權
  Then 請求被拒絕，理由是「送回地址不合格」，且使用者不會被送往任何地方

Scenario: 營運者移除前綴規則後，既有待授權請求不得再送回該位址
  Given 一筆送回地址為「https://oauth-redirect.googleusercontent.com/r/connector-a」的有效待授權請求
  And 營運者已從可信送回地址名單中移除「https://oauth-redirect.googleusercontent.com/r/*」
  When 使用者在授權頁允許或拒絕該筆待授權請求
  Then 操作被拒絕，理由是「送回地址不合格」
```

### US-04 — 既有固定位址、本機位址與預設名單行為 [priority: P0]
**As a** 使用者, **I want** 既有的固定位址雲端外掛與本機外掛維持原本行為，且預設名單開箱即支援 Gemini 與 Claude, **so that** 既有整合不被破壞且新外掛不需額外設定。

```gherkin
Scenario: 固定位址逐字相符時登記成功
  Given 可信送回地址名單包含固定位址「https://claude.ai/api/mcp/auth_callback」
  When 外掛以「https://claude.ai/api/mcp/auth_callback」進行外掛登記
  Then 登記成功，外掛拿到一個新的外掛代號

Scenario: 固定位址多出額外路徑時拒絕登記
  Given 可信送回地址名單包含固定位址「https://claude.ai/api/mcp/auth_callback」
  When 外掛以「https://claude.ai/api/mcp/auth_callback/extra」進行外掛登記
  Then 登記被拒絕，理由是「送回地址不合格」

Scenario: 本機非加密位址維持既有規則
  Given 外掛以本機非加密位址進行外掛登記
  When 外掛登記並隨後以同路徑不同連接埠請求外掛授權
  Then 登記成功且請求授權視為同一送回地址

Scenario: 未覆寫可信送回地址名單時預設包含 Gemini 前綴與 Claude 固定位址
  Given 營運者未額外設定可信送回地址名單
  When 系統啟動並載入預設名單
  Then 名單同時包含 Claude 固定位址與「https://oauth-redirect.googleusercontent.com/r/*」
```

---

## 4. Business Flow & Logic

- **Flow:**
  1. 系統啟動時載入營運者的可信送回地址名單（未設定時使用包含 Claude 固定位址與 Gemini 路徑前綴規則的預設名單）。
  2. 外掛登記時，系統逐一查驗每個送回地址是否為合格本機非加密位址、命中固定位址，或命中合法路徑前綴規則且後續路徑乾淨無跳脫。
  3. 登記成功後，系統儲存該外掛此次登記的**完整送回地址**。
  4. 請求外掛授權時，系統先確認外掛代號存在且請求的送回地址同時仍在可信名單範圍內，並與該外掛已登記的完整送回地址一字不差（本機位址維持忽略連接埠）。
  5. 使用者在網頁允許或拒絕時，系統再次確認待授權請求所記的送回地址仍在現行可信名單內，才組出送回外掛的地址。
- **Core Business Rules:**
  - 路徑前綴規則語法為「加密協定、明確主機、至少一段非空路徑、以斜線加星號結尾」，不得含帳號密碼、查詢字串、頁內位置或其他位置的星號。
  - 命中路徑前綴規則的送回地址必須使用加密協定、主機與連接埠完全相符、前綴後至少有一段非空路徑、不得含查詢字串、頁內位置、空白區段、尾端斜線、反斜線、相對跳脫或編碼斜線／反斜線／點號。
  - 固定位址維持逐字比對，不會因結尾斜線被誤判為前綴。
  - 非本機送回地址在請求授權與換授權階段一律維持一字不差比對。
- **Edge Cases:**
  - 營運者名單中混有格式錯誤的前綴規則與合法規則：格式錯誤的規則直接忽略，不影響合法規則的運作，也不讓系統無法啟動。
  - 路徑前綴規則本身路徑含相對跳脫（如 `https://example.com/r/../*`）：視為不合格規則並忽略。

---

## 5. UI/UX Design & Interaction

- 本專案無畫面；外掛登記與授權請求的錯誤回應維持既有標準協定風格。

---

## 6. Non-Functional Requirements

- **Performance:** 每次登記與授權查驗僅做記憶體內字串與網址規則比對，無額外資料庫查詢或外部請求。
- **Security:**
  - 禁止整域前綴規則，防止誤信共用網域根目錄。
  - 禁止查詢字串與所有形式的路徑跳脫（包含百分號編碼變體與反斜線），防止開放式轉址與授權碼外洩。
  - 登記後仍綁定完整位址，避免同一雲端平台上的不同外掛互相冒用送回地址。
- **Compatibility:** 完全向下相容既有固定位址與本機位址；未設定自訂名單的既有部署升級後即自動支援 Gemini 雲端外掛。
- **Analytics / Tracking:** N/A。

---

## 7. Dependencies & Risks

- **External Dependencies:** Gemini 桌面應用程式的雲端外掛轉址前綴由 Google 維護（`https://oauth-redirect.googleusercontent.com/r/*`）；若未來變更，營運者可透過設定調整而無須改程式。
- **Known Risks:**
  - 若營運者在正式環境自行覆寫了可信送回地址名單環境變數，升級後需手動將 `https://oauth-redirect.googleusercontent.com/r/*` 加入該設定才會生效。

---

## 8. Appendix

- 需求簡述：同資料夾 `BRIEF.md`。
- 既有外掛授權規格：`.sdd/2026-09-27-connector-authorization/PRD.md`。
