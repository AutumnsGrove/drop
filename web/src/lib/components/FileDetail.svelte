<script lang="ts">
  import { tick } from 'svelte';
  import { Download, Link as LinkIcon, Trash2 } from '@lucide/svelte';
  import { downloadHref, type FileRecord, type Keep } from '../api';
  import { added, bytes, expiry, KEEP_CHOICES, keepOf, kind } from '../format';
  import { app } from '../state.svelte';

  // One file's page: the phone's file screen and the desktop's aside. The share section (mockups
  // phone-shared, phone-shared-password, and the aside on desktop) appears when sharing is set up.
  let { file, aside = false }: { file: FileRecord; aside?: boolean } = $props();

  const look = $derived(kind(file.name));
  const chosen = $derived(keepOf(file.expiresAt, app.now));
  const left = $derived(expiry(file.expiresAt, app.now));
  let busy = $state(false);
  let shareBusy = $state(false);
  let copied = $state(false);
  let passwordEditor = $state(false);
  let password = $state('');
  let passwordInput: HTMLInputElement | undefined = $state();
  let lastId = '';

  // A different file starts with its own share state, not the last one's.
  $effect(() => {
    if (lastId !== file.id) {
      lastId = file.id;
      copied = false;
      password = '';
      passwordEditor = false;
    }
  });

  const share = $derived(file.share);
  const passwordOn = $derived(passwordEditor || !!share?.hasPassword);

  async function pickKeep(value: Keep) {
    if (busy) return;
    busy = true;
    try {
      await app.changeKeep(file.id, value);
    } finally {
      busy = false;
    }
  }

  async function startShare() {
    if (shareBusy) return;
    shareBusy = true;
    try {
      await app.shareFile(file.id);
    } finally {
      shareBusy = false;
    }
  }

  async function togglePassword() {
    if (shareBusy) return;
    if (passwordOn) {
      passwordEditor = false;
      password = '';
      if (share?.hasPassword) {
        shareBusy = true;
        try {
          await app.saveSharePassword(file.id, '');
        } finally {
          shareBusy = false;
        }
      }
      return;
    }
    passwordEditor = true;
    await tick();
    passwordInput?.focus();
  }

  async function savePassword(event: SubmitEvent) {
    event.preventDefault();
    if (shareBusy || password.length === 0) return;
    shareBusy = true;
    try {
      if (await app.saveSharePassword(file.id, password)) {
        password = '';
        passwordEditor = false;
      }
    } finally {
      shareBusy = false;
    }
  }

  async function copyLink() {
    const url = share?.url;
    if (!url) return;
    let ok = false;
    if (navigator.clipboard?.writeText) {
      try {
        await navigator.clipboard.writeText(url);
        ok = true;
      } catch {
        // fall through to the older copy path
      }
    }
    if (!ok) {
      const field = document.createElement('textarea');
      field.value = url;
      field.setAttribute('readonly', '');
      field.style.position = 'fixed';
      field.style.opacity = '0';
      document.body.appendChild(field);
      field.select();
      try {
        ok = document.execCommand('copy');
      } catch {
        ok = false;
      }
      field.remove();
    }
    if (ok) {
      copied = true;
      window.setTimeout(() => (copied = false), 2000);
    }
  }

  async function stopShare() {
    if (shareBusy) return;
    shareBusy = true;
    try {
      await app.stopShare(file.id);
      passwordEditor = false;
      password = '';
      copied = false;
    } finally {
      shareBusy = false;
    }
  }
</script>

<div class={['detail', { aside }]}>
  <div class="hero kind {look.tint}" aria-hidden="true">{look.label}</div>
  <div class="titles">
    <h2 class="name">{file.name}</h2>
    <p class="meta">{bytes(file.size)}, {added(file.addedAt, app.now)}</p>
    {#if aside}
      <p class={['meta', { soon: left.soon }]}>{left.text}</p>
    {/if}
  </div>
  <!-- A download endpoint, not an app route: resolve() only resolves routes. -->
  <!-- eslint-disable-next-line svelte/no-navigation-without-resolve -->
  <a class="pill accent" href={downloadHref(file.id)}>
    <Download size={20} strokeWidth={1.7} aria-hidden="true" />Download
  </a>
  <div class="keep">
    <h3 id="keep-{file.id}">Keep for</h3>
    <div class="chips" role="group" aria-labelledby="keep-{file.id}">
      {#each KEEP_CHOICES as c (c.value)}
        <button
          type="button"
          class="chip"
          aria-pressed={chosen === c.value}
          disabled={busy}
          onclick={() => pickKeep(c.value)}
        >
          {#if chosen === c.value}<span class="mark" aria-hidden="true">✓</span>{/if}{c.label}
        </button>
      {/each}
    </div>
  </div>
  {#if app.settings?.sharing}
    {#if share}
      <div class="shared">
        <h3>Shared by link</h3>
        <p class="link">{share.url}</p>
        <p class="warn">
          Anyone with this link can download the file. It is not private. It stops working when the
          file expires.
        </p>
        <div class="pw-row">
          <span class="pw-label">
            Password <span class="pw-state">{share.hasPassword ? 'on' : 'off'}</span>
          </span>
          <button
            type="button"
            class="switch"
            role="switch"
            aria-checked={passwordOn}
            aria-label="Ask for a password"
            disabled={shareBusy}
            onclick={togglePassword}
          >
            <span class="track"><span class="knob"></span></span>
          </button>
        </div>
        {#if passwordOn}
          <form class="pw-form" onsubmit={savePassword}>
            <input
              bind:this={passwordInput}
              type="password"
              aria-label="Link password"
              placeholder="Set a password"
              autocomplete="new-password"
              bind:value={password}
            />
            <button
              type="submit"
              class="pill accent save"
              disabled={shareBusy || password.length === 0}
            >
              Save
            </button>
          </form>
          <p class="note">Send the password to them separately.</p>
        {/if}
        <div class="share-actions">
          <button type="button" class="pill copy" onclick={copyLink}>
            {copied ? 'Copied' : 'Copy link'}
          </button>
          <button type="button" class="pill" disabled={shareBusy} onclick={stopShare}>
            Stop sharing
          </button>
        </div>
      </div>
    {:else}
      <div class="share-ask">
        <button type="button" class="pill" disabled={shareBusy} onclick={startShare}>
          <LinkIcon size={20} strokeWidth={1.7} aria-hidden="true" />Share with a link
        </button>
        <p class="note">Puts a copy online for someone outside your network.</p>
      </div>
    {/if}
  {/if}
  <button type="button" class="pill danger delete" onclick={() => app.askDelete(file)}>
    <Trash2 size={20} strokeWidth={1.7} aria-hidden="true" />Delete file
  </button>
</div>

<style>
  .detail {
    display: flex;
    flex-direction: column;
    gap: 18px;
    padding: 4px 16px 24px;
  }

  .detail.aside {
    padding: 0;
    gap: 14px;
    height: 100%;
  }

  .hero {
    align-items: flex-end;
    justify-content: flex-start;
    height: 130px;
    padding: 16px;
    border-radius: var(--radius);
    font: 600 26px var(--display);
  }

  .aside .hero {
    height: 140px;
    padding: 14px;
    border-radius: 12px;
    font-size: 28px;
  }

  .name {
    margin: 0;
    font: 600 22px var(--display);
    overflow-wrap: anywhere;
  }

  .aside .name {
    font-size: 20px;
  }

  .meta {
    margin: 0;
    font-size: 13px;
    color: var(--dim);
  }

  .meta.soon {
    color: var(--warn);
  }

  .keep {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .keep h3 {
    margin: 0;
    font: 600 11px var(--type);
    letter-spacing: 0.12em;
    text-transform: uppercase;
    color: var(--dim);
  }

  .aside .delete {
    margin-top: auto;
    align-self: stretch;
  }

  .aside > :global(a.pill) {
    align-self: stretch;
  }

  .share-ask {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .note {
    margin: 0;
    font-size: 12.5px;
    color: var(--dim);
    text-align: center;
  }

  .shared {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 16px;
    border-radius: var(--radius);
    background: var(--card);
  }

  .shared h3 {
    margin: 0;
    font: 600 11px var(--type);
    letter-spacing: 0.12em;
    text-transform: uppercase;
    color: var(--accent);
  }

  .link {
    margin: 0;
    font:
      13px ui-monospace,
      monospace;
    overflow-wrap: anywhere;
  }

  .warn {
    margin: 0;
    font-size: 12.5px;
    color: var(--warn);
  }

  .pw-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
  }

  .pw-label {
    font-size: 14px;
  }

  .pw-state {
    font-size: 12.5px;
    color: var(--dim);
  }

  .switch {
    display: flex;
    align-items: center;
    justify-content: center;
    flex: none;
    width: 52px;
    height: var(--tap);
    padding: 0;
    border: 0;
    background: transparent;
  }

  .switch .track {
    position: relative;
    display: block;
    width: 48px;
    height: 28px;
    border-radius: 99px;
    background: var(--pressed);
  }

  .switch .knob {
    position: absolute;
    top: 2px;
    left: 2px;
    width: 24px;
    height: 24px;
    border-radius: 50%;
    background: var(--text);
  }

  .switch[aria-checked='true'] .track {
    background: var(--accent);
  }

  .switch[aria-checked='true'] .knob {
    left: 22px;
  }

  .pw-form {
    display: flex;
    gap: 8px;
  }

  .pw-form input {
    flex: 1;
    min-width: 0;
    height: var(--tap);
    padding: 0 16px;
    border: 1px solid var(--line);
    border-radius: var(--pill);
    background: var(--ground);
    color: var(--text);
    font-size: 14px;
  }

  .save {
    flex: none;
    min-height: var(--tap);
    padding: 0 16px;
    font-size: 14px;
  }

  .share-actions {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 8px;
  }

  .copy {
    background: var(--accent);
    color: var(--ink);
    font-weight: 600;
  }

  @media (min-width: 900px) {
    .copy {
      background: var(--raised);
      color: var(--text);
      font-weight: 500;
    }
  }
</style>
