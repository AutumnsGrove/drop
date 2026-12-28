import type { Meta } from "./validate";

// The link pages (mockups link-download, link-password, link-expired). No script at all: the password
// form is a plain POST, the download a plain link, so the page needs no nonce and no external request.

const esc = (s: string): string =>
  s.replace(
    /[&<>"']/g,
    (c) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[
        c
      ] ?? c,
  );

const TINTS: Record<string, string> = {
  zip: "archive",
  rar: "archive",
  "7z": "archive",
  tar: "archive",
  gz: "archive",
  bz2: "archive",
  xz: "archive",
  pdf: "pdf",
  doc: "pdf",
  docx: "pdf",
  odt: "pdf",
  rtf: "pdf",
  pages: "pdf",
  mp4: "video",
  mov: "video",
  mkv: "video",
  webm: "video",
  avi: "video",
  m4v: "video",
  txt: "text",
  md: "text",
  csv: "text",
  json: "text",
  log: "text",
  yml: "text",
  yaml: "text",
  jpg: "image",
  jpeg: "image",
  png: "image",
  gif: "image",
  webp: "image",
  heic: "image",
  svg: "image",
  avif: "image",
};

function kind(name: string): { label: string; tint: string } {
  const dot = name.lastIndexOf(".");
  const ext = dot > 0 ? name.slice(dot + 1).toLowerCase() : "";
  const label = ext.length >= 1 && ext.length <= 4 ? ext.toUpperCase() : "FILE";
  return { label, tint: TINTS[ext] ?? "other" };
}

function bytes(n: number): string {
  if (n < 1024) return `${n} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let value = n / 1024;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  const text =
    value < 10
      ? value.toFixed(1).replace(/\.0$/, "")
      : String(Math.round(value));
  return `${text} ${units[unit]}`;
}

function available(expires: number | null, now: number): string {
  if (expires === null) return "Available until the sender stops sharing.";
  const days = Math.ceil((expires - now) / 86_400);
  if (days <= 1) return "Available for 1 more day.";
  return `Available for ${days} more days.`;
}

const CSS = `
:root{color-scheme:dark}
*{box-sizing:border-box}
body{margin:0;min-height:100dvh;background:#0b1118;background-image:radial-gradient(520px 260px at 4% -60px,rgba(98,182,240,.1),transparent 70%);color:#e9ecf1;font-family:system-ui,-apple-system,'Segoe UI',sans-serif;line-height:1.45;-webkit-font-smoothing:antialiased}
button,input{font:inherit;color:inherit}
button{cursor:pointer}
a{color:#62b6f0}
:focus-visible{outline:2px solid #62b6f0;outline-offset:2px}
.page{min-height:100dvh;display:flex;flex-direction:column;padding:22px 16px}
.inner{width:100%;max-width:420px;margin:0 auto;flex:1;display:flex;flex-direction:column}
.brand{display:flex;align-items:center;gap:10px}
.mark{width:28px;height:28px;border-radius:8px;overflow:hidden;display:flex;flex:none}
.brand h1{margin:0;font-size:22px;font-weight:700;letter-spacing:-.6px}
.center{flex:1;display:flex;flex-direction:column;justify-content:center}
.card{background:#121b25;border-radius:16px;padding:16px;display:flex;flex-direction:column;gap:14px}
.tile{border-radius:12px;height:130px;display:flex;align-items:flex-end;padding:16px;font-size:28px;font-weight:600}
.tint-archive{background:#4a4368}.tint-pdf{background:#6a423b}.tint-video{background:#3c5a48}
.tint-text{background:#35506e}.tint-image{background:#4b3d5e}.tint-other{background:#3d4b5c}
.name{margin:0;font-size:22px;font-weight:600;overflow-wrap:anywhere}
.meta{margin:0;color:#93a2b4;font-size:13px}
.pill{display:inline-flex;align-items:center;justify-content:center;gap:8px;min-height:52px;padding:0 20px;border:0;border-radius:999px;font-size:15px;font-weight:600;text-decoration:none;background:#62b6f0;color:#061827;white-space:nowrap;cursor:pointer}
.note{margin:14px 8px 0;font-size:12.5px;color:#93a2b4;text-align:center}
.wide{width:100%}
.card.prompt{padding:20px;gap:12px}
.card.prompt h2{margin:0;font-size:22px;font-weight:600}
.card.prompt p{margin:0;font-size:13.5px;color:#93a2b4}
.card.prompt input{height:48px;border-radius:999px;border:1px solid rgba(233,236,241,.08);background:#0b1118;color:#e9ecf1;padding:0 16px;font-size:14px}
.card.prompt input::placeholder{color:#93a2b4;opacity:1}
.error{margin:0;font-size:13.5px;color:#f29486}
.gone{text-align:center;display:flex;flex-direction:column;gap:10px;padding:0 16px}
.gone h2{margin:0;font-size:30px;font-weight:600;letter-spacing:-.4px}
.gone p{margin:0;color:#93a2b4;font-size:14px}
`;

// The app's own icon, the parcel carried by a balloon over the town at night (design/icon/parcel.svg),
// inlined so the page still makes no external request and needs no img-src in its CSP.
const ICON = `<svg aria-hidden="true" width="28" height="28" viewBox="0 0 512 512" focusable="false">
<rect width="512" height="512" fill="#0b1118"/>
<g transform="translate(256 256) scale(1) translate(-256 -256)">
<g fill="#fdf6e3"><path d="M78 78Q82 92 96 96Q82 100 78 114Q74 100 60 96Q74 92 78 78Z"/><path d="M436 137Q438.9 147.1 449 150Q438.9 152.9 436 163Q433.1 152.9 423 150Q433.1 147.1 436 137Z"/><path d="M92 289Q94.4 297.6 103 300Q94.4 302.4 92 311Q89.6 302.4 81 300Q89.6 297.6 92 289Z"/></g>
<path fill="#22344a" d="M-80 640V436H-10L58 394L116 436V466H158V430H196V458L232 434L268 458V472H314V442H342V448H368L424 406L480 448V430H592V640Z"/>
<g fill="#f4c877"><rect x="94" y="446" width="24" height="26" rx="3"/><rect x="394" y="456" width="24" height="26" rx="3"/></g>
<path fill="#f07c5a" d="M256 36C168 36 112 96 112 170C112 238 180 288 232 306H280C332 288 400 238 400 170C400 96 344 36 256 36Z"/>
<path fill="#f9c9a0" d="M256 36C214 36 192 96 192 170C192 238 222 288 240 306H272C290 288 320 238 320 170C320 96 298 36 256 36Z"/>
<rect x="228" y="302" width="56" height="14" rx="7" fill="#f07c5a"/>
<path d="M236 314L196 362M276 314L316 362" stroke="#fdf6e3" stroke-width="9" stroke-linecap="round" fill="none"/>
<rect x="172" y="354" width="168" height="124" rx="12" fill="#c99a66"/>
<rect x="172" y="354" width="168" height="30" rx="12" fill="#dcb27f"/>
<path fill="#62b6f0" d="M244 354h24v56h72v22h-72v46h-24v-46h-72v-22h72Z"/>
</g></svg>`;
const DOWNLOAD = `<svg aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M12 4v12M6 11l6 6 6-6M5 20h14"/></svg>`;

function page(title: string, body: string): string {
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${esc(title)}</title>
<style>${CSS}</style>
</head>
<body>
<div class="page"><main class="inner">
<header class="brand"><span class="mark">${ICON}</span><h1>parcel</h1></header>
${body}
</main></div>
</body>
</html>`;
}

/** The page for a live link: the file, then Download. */
export function linkPage(meta: Meta, id: string, now: number): string {
  const look = kind(meta.name);
  const body = `<div class="center"><div class="card">
<div class="tile tint-${look.tint}">${esc(look.label)}</div>
<div><h2 class="name">${esc(meta.name)}</h2><p class="meta">${esc(bytes(meta.size))}. ${esc(available(meta.expires, now))}</p></div>
<a class="pill wide" href="/d/${id}/file">${DOWNLOAD}Download</a>
</div>
<p class="note">Someone shared this with you. Only download files from people you know.</p></div>`;
  return page("Shared file", body);
}

/** The password prompt. With an error it says the guess was wrong. */
export function passwordPage(id: string, wrong: boolean): string {
  const body = `<div class="center"><div class="card prompt">
<h2>This file has a password</h2>
<p>Ask the person who sent the link for it.</p>
<form method="post" action="/d/${id}" class="card prompt" style="padding:0;gap:10px">
<input type="password" name="password" aria-label="Password" placeholder="Password" autocomplete="off" required>
${wrong ? '<p class="error" role="alert">That password is not right.</p>' : ""}
<button type="submit" class="pill wide">Open</button>
</form>
</div></div>`;
  return page("Password needed", body);
}

/** Revoked, expired, malformed or never existed: one page, no hint which. */
export function gonePage(): string {
  const body = `<div class="center"><div class="gone">
<h2>This link has expired</h2>
<p>The file is no longer available. Ask the person who sent it for a new link.</p>
</div></div>`;
  return page("Link expired", body);
}
