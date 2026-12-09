/**
 * <任意一份 Markdown> -> <任意一份 PDF>。由 render.sh 以環境變數驅動。
 *
 * Two passes: the first measures which page each section lands on, the second
 * prints again with those numbers filled into the table of contents. Cover and
 * body are printed separately so the cover carries no header or footer, then
 * merged by merge.py (pdfunite drops the outline; pypdf keeps it).
 *
 * 來源、輸出、封面全部讀環境變數（全部由 render.sh 設定）：
 *   SRC_MD        來源 Markdown（必要）
 *   BUILD_DIR     中繼檔輸出目錄（必要）
 *   DOC_VERSION   頁首右上角的版本字樣
 *   DOC_COPYRIGHT 頁尾左下角那一句；沒有就留空
 *   DOC_WATERMARK 每一頁的斜向浮水印；沒有就不畫
 *   COVER_JSON    封面設定的 JSON 檔路徑；空字串代表不要封面
 */
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { execFileSync } from 'node:child_process';
import MarkdownIt from 'markdown-it';
import anchor from 'markdown-it-anchor';
import katexPlugin from '@vscode/markdown-it-katex';
import puppeteer from 'puppeteer-core';

const HERE = path.dirname(fileURLToPath(import.meta.url));
const SRC = must('SRC_MD');
const OUT = must('BUILD_DIR');

/** 環境變數沒設就直接死，不要用一個看起來合理的預設值頂替：那會安靜地產出
 *  一份指向錯誤來源的 PDF。 */
function must(name) {
  const v = process.env[name];
  if (!v) throw new Error(`build.mjs 需要環境變數 ${name}，由 render.sh 設定`);
  return v;
}

fs.mkdirSync(OUT, { recursive: true });

/** Chrome, wherever this machine keeps it. The puppeteer cache path carries a
 *  version number that changes under you, so the directory is read rather than
 *  spelled out. CHROME_PATH wins if set. */
function findChrome() {
  if (process.env.CHROME_PATH) return process.env.CHROME_PATH;

  const candidates = [];
  for (const root of [
    path.join(os.homedir(), '.cache', 'puppeteer', 'chrome'),
    path.join(os.homedir(), 'Library', 'Caches', 'puppeteer', 'chrome'),
  ]) {
    if (!fs.existsSync(root)) continue;
    for (const version of fs.readdirSync(root).sort().reverse()) {
      const app = 'Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing';
      candidates.push(
        path.join(root, version, 'chrome-mac-arm64', app),
        path.join(root, version, 'chrome-mac-x64', app),
        path.join(root, version, 'chrome-linux64', 'chrome')
      );
    }
  }
  candidates.push(
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    '/Applications/Chromium.app/Contents/MacOS/Chromium',
    '/usr/bin/google-chrome',
    '/usr/bin/chromium'
  );

  const found = candidates.find((p) => fs.existsSync(p));
  if (!found) {
    throw new Error(
      'No Chrome found. Install one, or set CHROME_PATH to the binary.\n' +
        'A puppeteer-managed copy works: npx @puppeteer/browsers install chrome@stable'
    );
  }
  return found;
}

/** poppler is optional: without it the table of contents simply has no page
 *  numbers. The anchor links still work, so this degrades rather than fails. */
function hasPoppler() {
  try {
    execFileSync('pdfinfo', ['-v'], { stdio: 'ignore' });
    execFileSync('pdftotext', ['-v'], { stdio: 'ignore' });
    return true;
  } catch {
    return false;
  }
}

let raw = fs.readFileSync(SRC, 'utf8');

/** 只對程式碼以外的部分套用 fn。程式碼區塊與行內程式碼先換成佔位符，處理完再放回，
 *  所以文件裡示範 Markdown 語法的程式碼（`![x](fig.png)`、「注意：」開頭的範例）不會被
 *  改寫成圖片或 callout，也不會因為範例圖檔不存在而中止轉檔。 */
const HOLD = '\u0000';
function outsideCode(text, fn) {
  const saved = [];
  const masked = text.replace(/^[ \t]*(`{3,}|~{3,})[^\n]*\n[\s\S]*?^[ \t]*\1[ \t]*$|`[^`\n]+`/gm, (m) => {
    saved.push(m);
    return `${HOLD}${saved.length - 1}${HOLD}`;
  });
  return fn(masked).replace(new RegExp(`${HOLD}(\\d+)${HOLD}`, 'g'), (_, i) => saved[Number(i)]);
}

/* ── 1. 切出目錄與內文 ──────────────────────────────── */

const tocStart = raw.indexOf('## 目錄');
const tocEnd = raw.indexOf('\n## ', tocStart + 1);
// 目錄可以用 `-` 條列，也可以用 `1.` 有序清單。有序清單的編號先換成 `-`，否則印出來是
// 「1. 1. 概觀」，而且回填頁碼的選擇器只認 ul，頁碼會整排不見。
const tocBlock = raw
  .slice(tocStart, tocEnd)
  .replace(/^## 目錄\s*/, '')
  .replace(/^(\s*)\d+\.\s+(?=\[)/gm, '$1- ');
const docTitle = raw.slice(0, tocStart).match(/^#\s+(.+)$/m)[1].trim();
let body = raw.slice(tocEnd + 1);

/* ── 1b. 圖片路徑改寫成絕對路徑 ───────────────────────
   HTML 產在暫存目錄、以 file:// 載入，所以來源 md 裡的相對路徑一律失效：
   `![x](fig.png)` 會去找 <暫存目錄>/fig.png，結果是一張破圖，**不報錯**。

   三種看似合理的寫法都不行，所以這裡只產出第四種：
     ![x](fig.png)                        -> 破圖
     ![x](/abs/path with space/fig.png)   -> 路徑含空白就不被當成圖，整行原樣印出
     ![x](file:///abs/path/fig.png)       -> markdown-it 的 validateLink 預設封鎖 file:
     ![x](/abs/path%20with%20space/f.png) -> 可用

   相對路徑以**來源 md 所在目錄**為基準。 */
const SRC_DIR = path.dirname(path.resolve(SRC));
const encodePath = (abs) => abs.split('/').map(encodeURIComponent).join('/');
body = outsideCode(body, (text) => text.replace(/!\[([^\]]*)\]\(\s*([^)\s]+)\s*\)/g, (whole, alt, src) => {
  if (/^(https?:|data:)/i.test(src)) return whole;          // 外部圖與內嵌資料原樣放行
  const abs = path.resolve(SRC_DIR, decodeURIComponent(src));
  if (!fs.existsSync(abs)) {
    // 直接失敗，不要留一張破圖。交付物上的破圖沒有人會在轉檔當下發現，
    // 而 `pdftotext | grep '!\['` 也抓不到：markdown-it 仍然產出了 <img>，
    // 只是 src 指向不存在的檔案。
    throw new Error(`找不到圖片：${src}\n  來源：${SRC}\n  解析成：${abs}`);
  }
  return `![${alt}](${encodePath(abs)})`;
}));

/* 目錄裡既有的 anchor，用來讓標題 id 與原文連結一致 */
const anchorMap = new Map();
for (const m of tocBlock.matchAll(/\[([^\]]+)\]\(#([^)]+)\)/g)) {
  anchorMap.set(stripInline(m[1]), m[2]);
}
/** Strips markdown emphasis. NOT underscores: `user_id` and `created_at` are
 *  identifiers, and eating those breaks the anchor lookup. */
function stripInline(s) {
  return s.replace(/[`*]/g, '').trim();
}

/* ── 2. 標記 → callout 與語意記號（產出不含任何 emoji 字元）── */

// 段落開頭的「關鍵：」「注意：」「安全性：」（可包在粗體裡）轉成 callout 區塊。
// 既有文件裡段落開頭的紅圈、警告、鎖頭 emoji 也照樣轉，其餘 emoji 一律刪掉。
const CLS = { 關鍵: 'critical', 注意: 'warn', 安全性: 'lock' };
const LABEL = { critical: '關鍵', warn: '注意', lock: '安全性' };
const TEXT_MARK = /^(\*\*)?(關鍵|注意|安全性)[：:]/u;
const EMOJI_MARK = /^(\u{1F534}|\u{26A0}\u{FE0F}?|\u{1F512})\s*/u;
const emojiClass = (e) => (e === '\u{1F534}' ? 'critical' : e === '\u{1F512}' ? 'lock' : 'warn');

function calloutOf(line) {
  const m = line.match(TEXT_MARK);
  if (m) {
    let rest = line.slice(m[0].length);
    // **注意：**後文 → 後文；**注意：整句粗體** → **整句粗體**
    if (m[1]) rest = rest.startsWith('**') ? rest.slice(2) : '**' + rest;
    return { cls: CLS[m[2]], rest: rest.trimStart() };
  }
  const e = line.match(EMOJI_MARK);
  return e ? { cls: emojiClass(e[1]), rest: line.slice(e[0].length) } : null;
}

// Only real emoji. U+2600-27BF holds ✓ (U+2713) and other plain text symbols,
// so sweeping that whole range would eat the check marks in the 必填 columns.
const EMOJI = /[\u{1F300}-\u{1FAFF}\u{FE0F}\u{26A0}\u{2705}\u{274C}\u{2757}\u{2B50}]/gu;

body = outsideCode(body, (text) => {
  // 2a. 標題行開頭的 emoji → 標題上色
  text = text.replace(/^(#{2,6})\s*(\u{1F534}|\u{26A0}\u{FE0F}?|\u{1F512})\s*(.+)$/gmu,
    (_, hashes, sym, rest) => `${hashes} {.is-${emojiClass(sym)}} ${rest}`);

  // 2b. 段落開頭的標記 → callout 區塊（含後續連續行）。只認段落的第一行：
  // 段落中間某一行剛好以「注意：」開頭，是同一段的延續，不另開框。
  const lines = text.split('\n');
  const out = [];
  for (let i = 0; i < lines.length; i++) {
    const startsPara = i === 0 || lines[i - 1].trim() === '' || /^#{1,6}\s/.test(lines[i - 1]);
    const c = startsPara ? calloutOf(lines[i]) : null;
    if (!c) {
      out.push(lines[i]);
      continue;
    }
    const buf = [c.rest];
    // A continuation line starting with ** is bold text, not a list item;
    // stopping on it would strand the rest of the sentence outside the callout.
    while (
      i + 1 < lines.length &&
      lines[i + 1].trim() !== '' &&
      !/^(#{1,6}\s|\||>|```|~~~|[-*+]\s|\d+\.\s|\u0000)/.test(lines[i + 1])
    ) {
      buf.push(lines[++i]);
    }
    out.push(`<div class="callout ${c.cls}"><span class="label">${LABEL[c.cls]}</span>`, '', buf.join('\n'), '', '</div>', '');
  }
  text = out.join('\n');

  // 2c. 表格儲存格、清單裡的殘餘 emoji
  return text
    .replace(/\u{2705}/gu, '<span class="yes">✓</span>')
    .replace(/\u{274C}/gu, '<span class="no">×</span>')
    .replace(/\u{1F534}\s*/gu, '<span class="dot critical"></span>')
    .replace(/\u{26A0}\u{FE0F}?\s*/gu, '<span class="dot warn"></span>')
    .replace(/\u{1F512}\s*/gu, '<span class="dot lock"></span>')
    .replace(EMOJI, '');
});

/* ── 3. Markdown → HTML ─────────────────────────────── */

const md = new MarkdownIt({ html: true, linkify: false, typographer: false })
  .use(katexPlugin.default ?? katexPlugin)
  .use(anchor, {
  level: [2, 3, 4, 5, 6],
  slugify: (s) => {
    const key = stripInline(s.replace(/^\{\.is-\w+\}\s*/, ''));
    return (
      anchorMap.get(key) ??
      key
        .toLowerCase()
        .replace(/[\s]+/g, '-')
        .replace(/[^\w一-鿿—-]/g, '')
    );
  },
});

md.core.ruler.push('heading_class', (state) => {
  for (let i = 0; i < state.tokens.length; i++) {
    const t = state.tokens[i];
    if (t.type !== 'heading_open') continue;
    const inline = state.tokens[i + 1];
    const m = inline.content.match(/^\{\.(is-\w+)\}\s*/);
    if (!m) continue;
    t.attrJoin('class', m[1]);
    inline.content = inline.content.slice(m[0].length);
    if (inline.children?.[0]?.type === 'text') {
      inline.children[0].content = inline.children[0].content.replace(/^\{\.is-\w+\}\s*/, '');
    }
  }
});

const bodyHtml = md.render(body);
const tocHtml = md.render(tocBlock);

/* ── 4. 組 HTML ─────────────────────────────────────── */

const css = fs.readFileSync(path.join(HERE, 'print.css'), 'utf8');

/* KaTeX 的樣式表。字型在 CSS 裡是相對路徑（url(fonts/...)），而 HTML 產在 build/
   底下、以 file:// 載入，所以一定要改寫成絕對路徑，否則公式會退化成沒有字型的
   fallback 字形，而且不會有任何錯誤訊息。 */
const katexDir = fs.realpathSync(path.join(HERE, 'node_modules', 'katex', 'dist'));
const katexCss = fs
  .readFileSync(path.join(katexDir, 'katex.min.css'), 'utf8')
  .replace(/url\((['"]?)fonts\//g, `url($1file://${katexDir}/fonts/`);
/* 浮水印。`position: fixed` 在 Chromium 列印時會**每一頁各畫一次**，所以一個元素
   就夠，不必為每一頁插一份。放在 shell 裡，封面與內文共用同一段。 */
const watermark = process.env.DOC_WATERMARK
  ? `<div class="watermark">${process.env.DOC_WATERMARK}</div>`
  : '';

const shell = (inner) => `<!DOCTYPE html>
<html lang="zh-Hant"><head><meta charset="utf-8">
<title>${docTitle}</title><style>${katexCss}</style><style>${css}</style></head>
<body>${watermark}${inner}</body></html>`;

/* 封面。COVER_JSON 沒給就不產，`--no-cover` 走的是這條。
   欄位全部選填，沒給的整塊不渲染，所以同一份樣板撐得住「有 logo 沒保密聲明」
   這類組合，不需要為每種組合各寫一份。 */
const coverCfg = process.env.COVER_JSON
  ? JSON.parse(fs.readFileSync(process.env.COVER_JSON, 'utf8'))
  : null;

/** 圖片一律內嵌成 data URI。cover.html 產在暫存目錄、以 file:// 載入，相對路徑
 *  會靜默失敗（跟 KaTeX 字型同一個坑），而內嵌之後 PDF 也不再依賴外部檔案。 */
function dataUri(file) {
  const ext = path.extname(file).slice(1).toLowerCase();
  const mime = ext === 'svg' ? 'image/svg+xml' : `image/${ext === 'jpg' ? 'jpeg' : ext}`;
  return `data:${mime};base64,${fs.readFileSync(file).toString('base64')}`;
}

function coverHtml(c) {
  const bits = [];
  if (c.logo) bits.push(`<img class="logo" src="${dataUri(c.logo)}" alt="">`);
  if (c.eyebrow) bits.push(`<div class="eyebrow">${c.eyebrow}</div>`);
  bits.push('<div class="rule"></div>');
  // 兩種換行都收：命令列上打的是「反斜線 n」兩個字元，而 JSON 裡也可能是真的
  // 換行字元。只認其中一種的話，另一種會安靜地被當成空白排在同一行。
  bits.push(`<h1>${(c.title ?? '').replace(/\\n|\n/g, '<br>')}</h1>`);
  bits.push('<div class="rule"></div>');
  if (c.sub) bits.push(`<div class="sub">${c.sub}</div>`);
  if (c.meta?.length) {
    bits.push(
      `<div class="meta">${c.meta.map((x) => `<span>${x}</span>`).join('<i>|</i>')}</div>`
    );
  }
  if (c.note) bits.push(`<div class="note">${c.note}</div>`);
  return `<section class="cover">${bits.join('\n  ')}</section>`;
}

if (coverCfg) fs.writeFileSync(path.join(OUT, 'cover.html'), shell(coverHtml(coverCfg)));

fs.writeFileSync(
  path.join(OUT, 'main.html'),
  shell(`
<section class="toc-page">
  <div class="toc-title">目錄</div>
  <nav class="toc">${tocHtml}</nav>
</section>
<main>${bodyHtml}</main>`)
);

/* ── 5. 版面後處理 + 列印 ───────────────────────────── */

const MARGIN = { top: '17mm', bottom: '18mm', left: '16mm', right: '16mm' };

const layoutFix = () => {
  const w = (s) => [...s].reduce((n, c) => n + (/[⺀-鿿＀-￯]/.test(c) ? 2 : 1), 0);

  document.querySelectorAll('table').forEach((table) => {
    const headCells = [...(table.querySelector('thead tr')?.cells ?? [])];
    const rows = [...table.querySelectorAll('tbody tr')];
    const n = headCells.length;
    if (!n) return;

    const cols = Array.from({ length: n }, (_, i) => {
      const cells = rows.map((r) => r.cells[i]).filter(Boolean);
      const texts = cells.map((c) => c.textContent.trim());
      const widths = texts.map(w);
      const head = w(headCells[i].textContent.trim());
      const max = widths.length ? Math.max(...widths) : 0;
      const avg = widths.length ? widths.reduce((a, b) => a + b, 0) / widths.length : 0;
      const narrow = widths.length > 0 && max <= 4;
      // The longest unbreakable run (session_id, GUEST_QUOTA_EXCEEDED) sets a
      // floor, or the column gets narrower than an identifier it must hold.
      const maxToken = texts.reduce((m, t) => Math.max(m, ...t.split(/\s+/).map(w)), 0);
      const weight = narrow
        ? head + 1
        : Math.max(head + 2, avg * 0.72 + max * 0.28, Math.min(maxToken, 21) + 2);
      // 整欄都很短的話禁止換行。瀏覽器**會在連字號後面斷行**，所以 `E2-05`、
      // `F1-05` 這種案例編號會被拆成兩行，看起來像欄寬算錯。門檻取 6（半形計 1、
      // 全形計 2），剛好容得下編號與 `4 / 6` 這類格子，又不會讓四個中文字的欄位
      // 撐破版面。
      const nobreak = max > 0 && max <= 6;
      return { narrow, nobreak, weight, cells, head };
    });

    const total = cols.reduce((a, c) => a + c.weight, 0);
    const cg = document.createElement('colgroup');
    cols.forEach((c, i) => {
      const col = document.createElement('col');
      let pct = (c.weight / total) * 100;
      pct = c.narrow ? Math.max(6, Math.min(pct, 9)) : Math.max(8, Math.min(pct, 50));
      col.style.width = pct.toFixed(2) + '%';
      cg.appendChild(col);
      if (c.narrow) {
        headCells[i].classList.add('narrow');
        c.cells.forEach((cell) => cell.classList.add('narrow'));
      }
      if (c.nobreak) c.cells.forEach((cell) => cell.classList.add('nobreak'));
    });
    table.insertBefore(cg, table.firstChild);

    const sum = [...cg.children].reduce((a, col) => a + parseFloat(col.style.width), 0);
    [...cg.children].forEach((col) => {
      col.style.width = ((parseFloat(col.style.width) / sum) * 100).toFixed(2) + '%';
    });
  });

  // Short blocks must not split; long ones must, or a block that cannot fit
  // anywhere leaves most of a page empty.
  document.querySelectorAll('pre').forEach((pre) => {
    if (pre.getBoundingClientRect().height < 240) pre.classList.add('short');
  });
};

/* 大標縮到不要多折行。作者用 \n 指定的斷行照留，這裡只處理「一行本身太寬」。
   沒有這一步的話，長標題會自己折成兩行，而且完全靜默，只有打開 PDF 才看得到。

   注意：量的是渲染後的實際高度，不要改成「用隱藏探針量文字寬度」。探針量到的寬度
   只比容器多一點點，縮放比例接近 1，log 印出 32pt -> 32pt 而畫面照樣折行，看起來
   像功能有跑，其實沒有。 */
const fitCoverTitle = (floorPt) => {
  const h1 = document.querySelector('.cover h1');
  if (!h1) return null;
  const wanted = (h1.innerHTML.match(/<br/gi) || []).length + 1;   // 作者要的行數
  const ratio = 1.32;                                             // print.css 的 line-height
  const fits = () => h1.getBoundingClientRect().height <= wanted * ratio * px + 1;

  let px = parseFloat(getComputedStyle(h1).fontSize);
  const from = px;
  const floorPx = (floorPt / 72) * 96;
  if (fits()) return null;
  while (px > floorPx && !fits()) {
    px -= 0.75;
    h1.style.fontSize = px + 'px';
  }
  const toPt = (v) => +((v / 96) * 72).toFixed(1);
  return { from: toPt(from), to: toPt(px), fitted: fits() };
};

/* 浮水印縮到整串鋪得下。寫死字級的話，換一個長一點的字串就只看得到中段，看起來
   像浮水印壞掉，不像字級沒調。

   注意：不能用 `getBoundingClientRect().width` 量。元素是旋轉過的，那個 API 回的是
   旋轉後的外框寬度（約等於真實長度乘以 cos38°），拿它當分母會算出比原本更大的字級，
   畫面幾乎沒變而且照樣被裁掉。`offsetWidth` 是版面寬度，不受 transform 影響。

   注意：能放多長由角度決定，不是對角線長度。一條以 θ 傾斜、長度 L 的線要塞進
   w×h 的方框，條件是 L·cosθ ≤ w 且 L·sinθ ≤ h，取兩者較小的那個上限。直接拿
   hypot(w,h) 會超出左右邊界。 */
const fitWatermark = ({ w, h, deg }) => {
  const el = document.querySelector('.watermark');
  if (!el) return null;
  const natural = el.offsetWidth;
  if (!natural) return null;
  const rad = (deg * Math.PI) / 180;
  const room = Math.min(w / Math.cos(rad), h / Math.sin(rad));
  const px = parseFloat(getComputedStyle(el).fontSize);
  const scaled = px * ((room * 0.98) / natural);
  el.style.fontSize = scaled.toFixed(2) + 'px';
  return +((scaled / 96) * 72).toFixed(1);
};

/* 回傳實際填上頁碼的項目數。log 印的是這個數字，不是「找到幾個標題」：兩者不同時
   （例如目錄的結構跟選擇器對不上），PDF 上的目錄就是沒有頁碼。 */
const injectPageNumbers = (map) => {
  let n = 0;
  document.querySelectorAll('.toc > ul > li > a, .toc > ul > li > ul > li > a').forEach((a) => {
    const page = map[a.textContent.replace(/\s+/g, '')];
    if (!page) return;
    const span = document.createElement('span');
    span.className = 'pg';
    span.textContent = page;
    a.appendChild(span);
    n++;
  });
  return n;
};

const chrome = (tpl) =>
  `<div style="width:100%;font-size:7.5pt;color:#8a9199;font-family:'PingFang TC','Microsoft JhengHei','Noto Sans CJK TC',Helvetica,Arial,sans-serif;
     padding:0 16mm;display:flex;justify-content:space-between;align-items:center;">${tpl}</div>`;
const header = chrome(`<span>${docTitle}</span><span>${process.env.DOC_VERSION ?? ''}</span>`);
/* 頁尾左邊的版權宣告，整串由呼叫端給，沒給就留空。刻意不用當年年份組預設值：
   那樣同一份 md 跨年重產會得到不同的 PDF。 */
const copyright = process.env.DOC_COPYRIGHT ?? '';
const footer = chrome(
  `<span>${copyright}</span><span class="pageNumber"></span>`
);

const browser = await puppeteer.launch({ executablePath: findChrome(), headless: 'shell' });

/* A4 扣掉邊界之後的內容區，換算成 CSS px（96px = 1in）。 */
const mm2px = (v) => (v / 25.4) * 96;
const mmOf = (v) => parseFloat(v);
function contentWidthPx(margin) {
  return Math.round(mm2px(210 - mmOf(margin.left) - mmOf(margin.right)));
}
/* 浮水印的傾斜角，與 print.css 的 `rotate(-38deg)` 必須一致，兩邊對不上的話，
   算出來的字級會塞不下或留一大片空白。 */
const WATERMARK_DEG = 38;
function contentBoxPx(margin) {
  return {
    w: mm2px(210 - mmOf(margin.left) - mmOf(margin.right)),
    h: mm2px(297 - mmOf(margin.top) - mmOf(margin.bottom)),
    deg: WATERMARK_DEG,
  };
}

async function print(file, out, opts = {}) {
  const page = await browser.newPage();
  /* 注意：viewport 一定要先設成列印時的內容寬度。
     `page.evaluate` 在螢幕版面下跑，`page.pdf` 才依 A4 與邊界重新排版，而
     puppeteer 的預設 viewport 是 800px，比內容寬。量到的因此是另一種版面：
     封面大標在 800px 下排得下一行，於是自動縮排那一步判斷「不用縮」然後直接
     回傳，印出來照樣折行；表格欄寬與 `pre` 的長短分類也一樣量錯。
     症狀是「程式有跑、log 正常、PDF 不對」。 */
  const margin = opts.margin ?? MARGIN;
  await page.setViewport({ width: contentWidthPx(margin), height: 1123 });
  await page.goto('file://' + path.join(OUT, file), { waitUntil: 'networkidle0' });
  if (opts.fix) await page.evaluate(layoutFix);
  // 浮水印每一頁都畫，所以封面與內文各要縮一次（兩邊的邊界不同，對角線也不同）。
  await page.evaluate(fitWatermark, contentBoxPx(margin));
  if (opts.fitTitle) {
    const fitted = await page.evaluate(fitCoverTitle, 21);
    if (fitted && !fitted.fitted) {
      console.log(`警告：封面大標縮到下限 ${fitted.to}pt 仍排不下，會折行；用 \\n 自己斷行`);
    } else if (fitted) {
      console.log(`封面大標縮到排得下：${fitted.from}pt -> ${fitted.to}pt`);
    }
  }
  if (opts.pageMap) {
    const n = await page.evaluate(injectPageNumbers, opts.pageMap);
    console.log(`目錄標註頁碼：${n} 項`);
  }
  await page.pdf({
    path: path.join(OUT, out),
    format: 'A4',
    printBackground: true,
    margin: opts.margin ?? MARGIN,
    displayHeaderFooter: !!opts.chrome,
    headerTemplate: opts.chrome ? header : '<span></span>',
    footerTemplate: opts.chrome ? footer : '<span></span>',
    ...(opts.outline ? { tagged: true, outline: true } : {}),
  });
  await page.close();
}

if (coverCfg) {
  await print('cover.html', 'cover.pdf', {
    fitTitle: true,
    // 左右比內文寬：封面的兩條橫線內縮，用滿版邊界會顯得太長。
    margin: { top: '20mm', bottom: '20mm', left: '26mm', right: '26mm' },
  });
}

let pageMap = null;
if (hasPoppler()) {
  await print('main.html', 'pass1.pdf', { chrome: true, fix: true });

  const pass1 = path.join(OUT, 'pass1.pdf');
  const totalPages = parseInt(execFileSync('pdfinfo', [pass1]).toString().match(/Pages:\s+(\d+)/)[1], 10);
  const norm = (s) => s.replace(/\s+/g, '');
  const pageText = [];
  for (let i = 1; i <= totalPages; i++) {
    pageText[i] = norm(execFileSync('pdftotext', ['-f', String(i), '-l', String(i), pass1, '-']).toString());
  }

  pageMap = {};
  // 從第 2 頁起找：第 1 頁是目錄本身，每個標題都出現在那裡。每一章從前一章所在的頁
  // 往後找，所以內文前面提到後面章節的完整標題（「詳見 4. 附錄」）不會把那一章的
  // 頁碼拉到前面。
  let from = 2;
  for (const [text] of anchorMap) {
    // 只取有編號的章與節。更深的標題（`card`、`error`）在內文到處都是，會配到錯的頁。
    if (!/^\d+(\.\d+)?[.\s]/.test(text)) continue;
    const key = norm(text);
    for (let i = from; i <= totalPages; i++) {
      if (pageText[i].includes(key)) {
        pageMap[key] = i;
        from = i;
        break;
      }
    }
  }
} else {
  console.log('poppler 不在（pdfinfo/pdftotext）：目錄不標頁碼，錨點連結仍可用');
}

await print('main.html', 'main.pdf', { chrome: true, fix: true, pageMap, outline: true });
await browser.close();
console.log(`已產生 ${coverCfg ? 'cover.pdf 與 ' : ''}main.pdf，接著跑 merge.py`);
