# Runbook

`docs/runbook/` 放**照著做就能完成一件事**的步驟書：部署、發版、跑 migration、查某類故障、出事時怎麼止血。讀者可能在壓力下照著做，所以每一步都要能判斷成功或失敗。

寫法見 `runbook` skill，骨架在 `.rulesync/skills/runbook/template.md`。檔名 `runbook-<主題>.md`；給外部讀者（客戶、值班人員）的版本加 `.client` 後綴，例如 `runbook-<主題>.client.md`。

讀完要建立某種能力的角色指南放 [`../guide/`](../guide/)，不放這裡。

## 一覽

| 文件 | 什麼時候用 |
|---|---|
| [`runbook-acceptance.md`](./runbook-acceptance.md) | 發版前、CLI 升版後，用真的 CLI 與 Floci 驗收 |
| [`runbook-release.md`](./runbook-release.md) | dev → main 發版、打 tag、退版 |
| [`runbook-stacked-prs.md`](./runbook-stacked-prs.md) | 一個功能拆成幾支互相疊著的 PR |
