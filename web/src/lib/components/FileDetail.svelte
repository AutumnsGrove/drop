<script lang="ts">
  import { Download, Trash2 } from '@lucide/svelte';
  import { downloadHref, type FileRecord, type Keep } from '../api';
  import { added, bytes, expiry, KEEP_CHOICES, keepOf, kind } from '../format';
  import { app } from '../state.svelte';

  // One file's page: the phone's file screen and the desktop's aside. The share section arrives with
  // the sharing slice (D12); nothing here pretends it exists yet.
  let { file, aside = false }: { file: FileRecord; aside?: boolean } = $props();

  const look = $derived(kind(file.name));
  const chosen = $derived(keepOf(file.expiresAt, app.now));
  const left = $derived(expiry(file.expiresAt, app.now));
  let busy = $state(false);

  async function pickKeep(value: Keep) {
    if (busy) return;
    busy = true;
    try {
      await app.changeKeep(file.id, value);
    } finally {
      busy = false;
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
</style>
