# 發版：dev → main、打 tag

適用對象：負責發版的開發者，需要會用 `git` 與 `gh`。

這份文件涵蓋怎麼開 release PR、怎麼合併、怎麼發版（建執行檔、打 tag、建 GitHub Release），以及發錯版號或發版失敗時怎麼處理。發版產出什麼見 [`../spec/release.md`](../spec/release.md)。

---

## 1. 分支與合併方式

| 分支 | 用途 | 合進來的方式 |
|---|---|---|
| 功能分支（`feat/…`、`fix/…`、`docs/…`） | 一個變更一支 | PR 回 `dev`，**squash merge** |
| `dev` | 整合中的下一版 | PR 回 `main`，**merge commit** |
| `main` | 已發版的內容 | 只接受來自 `dev` 的 release PR |

**dev → main 不能用 squash。** squash 會把 dev 上的整段歷史壓成一個新 commit，main 與 dev 從此分岔，下一次 release PR 會冒出大量假衝突，而且回不去。

---

## 2. 開 release PR

1. 確認 dev 的 CI 是綠的：

   ```bash
   gh run list --branch dev --limit 3
   ```

2. 列出這次要發的 PR：

   ```bash
   git fetch origin
   git log --first-parent --oneline origin/main..origin/dev
   ```

3. 開 PR：

   ```bash
   gh pr create --base main --head dev --title "chore(release): vX.Y.Z"
   ```

4. 描述用 `change-summary` skill 寫：一個 PR 一句話的摘要表、檔案數與增減行數、需要注意的事（資料庫 migration、設定變更、外部契約變更，沒有也寫「這次沒有」）、不可 squash 的提醒、Test plan。

---

## 3. 合併與打 tag

1. 在 PR 頁面選 **Create a merge commit** 合併。

2. 先試算一次版號：

   ```bash
   gh workflow run release.yml --ref main -f version=vX.Y.Z -f dry_run=true
   sleep 5
   gh run list --workflow release.yml --limit 3
   ```

   從清單挑**剛剛建立的那一筆**（看建立時間），用它的 ID 跑 `gh run watch <run id>`。直接拿最新一筆可能盯到上一次的 run。job summary 會列出 tag 要指向的 commit、上一個 release，以及這次納入的 commit。試算也會用 GoReleaser 建一次四個平台的執行檔，建置失敗會在這一步就看到。

3. 確認無誤後正式建立，把試算時看到的 commit SHA 帶進去：

   ```bash
   gh workflow run release.yml --ref main -f version=vX.Y.Z -f expected_sha=<試算時的 SHA>
   ```

   試算之後有人合併進 main 的話，main 的 HEAD 對不上，workflow 會直接失敗，不會把 tag 打在沒看過的 commit 上。

完成後 `gh release view vX.Y.Z` 會顯示 tag、指向的 commit、自動產生的 release notes，以及四個 `agent-cli-adapters_X.Y.Z_<os>_<arch>.tar.gz` 與 `checksums.txt`。

版號格式是 `v<major>.<minor>.<patch>`，可加 `-rc.1` 這類 prerelease 後綴；帶後綴的會標成 prerelease，不會蓋掉 Latest。版號由人決定，workflow 不會從 commit 推算。

---

## 4. 發版失敗或發錯版號

發版失敗時先看停在哪一步：

| 停在哪一步 | GitHub 上留下什麼 | 怎麼辦 |
|---|---|---|
| `Build the release artifacts` | 什麼都沒有 | 修好、合進 main 之後重跑第 3 節 |
| `Create the Release and attach the binaries`，上傳時失敗 | 一個沒有 tag 的草稿 Release | `gh release delete vX.Y.Z --yes` 刪掉草稿，重跑第 3 節 |
| `Create the Release and attach the binaries`，公開時失敗 | 一個掛好執行檔的草稿 Release | 在 Release 頁面確認檔案齊全後按 Publish，或刪掉草稿重跑 |

workflow 拒絕覆蓋已存在的 tag。真的要重發同一個已經公開的版號：

1. 刪掉 Release 與 tag：

   ```bash
   gh release delete vX.Y.Z --cleanup-tag --yes
   ```

2. 重跑第 3 節。

**已經有人 fetch 過的 tag，刪掉之後還留在他們的本機。** 版號發出去超過幾分鐘，改發下一個 patch 版號比較安全。

---

## 5. 查某個改動從哪一版開始

用程式內容判斷，不要只靠 `git tag --contains <commit>`：只要有一次 release 不是用 merge commit（例如被 squash 過），同一個改動在 `dev` 與 `main` 就是不同的 commit，`--contains` 會漏掉較早的版本。

```bash
for t in $(git tag --sort=version:refname); do
  printf '%s ' "${t}"; git show "${t}:<檔案路徑>" 2>/dev/null | grep -c '<關鍵字>'
done
```

數字從 0 變成非 0 的那個 tag，就是開始包含這段程式的版本。變數與路徑之間一律寫 `"${t}:<路徑>"`：zsh 會把 `$t:p` 這種寫法的 `:p` 當成修飾字。

---

## 6. GitHub Actions 跑不起來時手動發版

Actions 因為帳號付款或額度問題整個停擺時（job 的 annotation 寫 `The job was not started because recent account payments have failed`），在本機照 workflow 的同樣步驟發。需要 [GoReleaser](https://goreleaser.com/) v2.20.3（版本跟 `release.yml` 一致）、`gh`、`go`。v0.1.0 就是這樣發的。

1. release PR 照第 2、3 節用 merge commit 合進 `main`，記下 `main` 的 HEAD：

   ```bash
   git fetch origin
   SHA=$(git rev-parse origin/main)
   VERSION=vX.Y.Z
   ```

2. 確認版號格式，而且本機與遠端都還沒有這個 tag：

   ```bash
   git ls-remote --tags origin "refs/tags/${VERSION}"
   git rev-parse -q --verify "refs/tags/${VERSION}"
   ```

   兩個都沒有輸出才繼續。

3. 在乾淨的 worktree 建置，tag 只建在本機，不推上去：

   ```bash
   git worktree add --detach /tmp/release-wt "${SHA}"
   cd /tmp/release-wt
   git tag "${VERSION}" "${SHA}"
   goreleaser release --clean --skip=publish
   tar -xzf dist/agent-cli-adapters_*_darwin_arm64.tar.gz agent-cli-adapters && ./agent-cli-adapters --version
   ```

   最後一行要印出不含 `v` 的版號。

4. 建草稿 Release、掛上產物、公開：

   ```bash
   gh release create "${VERSION}" --draft --target "${SHA}" --title "${VERSION}" --generate-notes \
     dist/*.tar.gz dist/checksums.txt
   gh release edit "${VERSION}" --draft=false
   ```

   帶 `-` 的版號加 `--prerelease`。公開時 GitHub 才在 `${SHA}` 建 tag，跟本機的 tag 指向同一個 commit。

5. 驗證：`gh release download` 下載一個壓縮檔與 `checksums.txt`，`shasum -a 256 -c` 核對，解開後執行 `--version`。最後移除 worktree：`git worktree remove --force /tmp/release-wt`。

---

## 7. 注意事項

| 項目 | 說明 |
|---|---|
| 不要 | dev → main 用 squash 或 rebase 合併 |
| 不要 | 直接 push 到 `main` 或 `dev` |
| 不要 | 用分支名當 tag 的目標；workflow 會先解析成 commit SHA，避免合併到打 tag 之間有人 push |
| 要 | merge 進 dev 之後看一次 dev 的 CI；PR 上的 CI 是在舊的 base 上跑的，合併後的組合只有 push 到 dev 那次的 CI 驗過 |
