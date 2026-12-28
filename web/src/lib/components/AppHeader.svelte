<script lang="ts">
  import { resolve } from '$app/paths';
  import { SlidersHorizontal } from '@lucide/svelte';
  import type { Snippet } from 'svelte';

  // The plain header: wordmark, an optional middle slot (the desktop search), settings.
  let { compact = false, children }: { compact?: boolean; children?: Snippet } = $props();
</script>

<header class={['top', { compact }]}>
  <a class="brand" href={resolve('/')}>
    <img class="logo" src="/icon-192.png" alt="" width="32" height="32" />
    <h1 class="wordmark">parcel</h1>
  </a>
  {#if children}
    <div class="slot">{@render children()}</div>
  {/if}
  <a class="round settings" href={resolve('/settings')} aria-label="Settings">
    <SlidersHorizontal size={20} strokeWidth={1.7} aria-hidden="true" />
  </a>
</header>

<style>
  .top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 22px 16px 10px;
  }

  .brand {
    display: flex;
    align-items: center;
    gap: 10px;
    text-decoration: none;
    color: var(--text);
  }

  .logo {
    display: block;
    flex: none;
    width: 32px;
    height: 32px;
    border-radius: 10px;
  }

  .wordmark {
    margin: 0;
    font: 700 26px var(--display);
    letter-spacing: -0.6px;
  }

  .compact .logo {
    width: 28px;
    height: 28px;
  }

  .compact .wordmark {
    font-size: 22px;
  }

  .slot {
    flex: 1;
    display: flex;
    justify-content: center;
  }

  @media (min-width: 900px) {
    .top {
      display: grid;
      grid-template-columns: 1fr auto 1fr;
      gap: 24px;
      padding: 0;
    }

    .brand {
      justify-self: start;
    }

    .slot {
      justify-self: center;
      width: 420px;
    }

    .settings {
      grid-column: 3;
      justify-self: end;
    }

    .compact .logo {
      width: 32px;
      height: 32px;
    }

    .compact .wordmark {
      font-size: 26px;
    }
  }
</style>
