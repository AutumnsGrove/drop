<script lang="ts">
  import { Link } from '@lucide/svelte';
  import { resolve } from '$app/paths';
  import type { FileRecord } from '../api';
  import { bytes, expiry, kind } from '../format';
  import { app } from '../state.svelte';

  // One file in the list: a row on a phone, a card in the desktop grid.
  let { file, selected = false }: { file: FileRecord; selected?: boolean } = $props();

  const look = $derived(kind(file.name));
  const left = $derived(expiry(file.expiresAt, app.now));
</script>

<a class={['file', { selected }]} href={resolve('/f/[id]', { id: file.id })}>
  <span class={['kind', 'tile', look.tint]} aria-hidden="true">{look.label}</span>
  <span class="info">
    <span class="name">{file.name}</span>
    <span class="size">{bytes(file.size)}</span>
    <span class={['left', { soon: left.soon }]}>{left.text}</span>
  </span>
  {#if file.share}
    <span class="shared"><Link size={13} strokeWidth={1.7} aria-hidden="true" />Shared</span>
  {/if}
</a>

<style>
  .file {
    display: flex;
    align-items: center;
    gap: 14px;
    flex: none;
    padding: 12px 16px 12px 12px;
    border-radius: var(--radius);
    background: var(--card);
    color: var(--text);
    text-decoration: none;
  }

  .tile {
    width: 52px;
    height: 52px;
    font: 600 11px var(--type);
  }

  .info {
    display: flex;
    flex: 1;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }

  .name {
    font-size: 15px;
    font-weight: 500;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .size,
  .left {
    font-size: 12.5px;
    color: var(--dim);
    white-space: nowrap;
  }

  .left.soon {
    color: var(--warn);
  }

  .shared {
    display: flex;
    align-items: center;
    gap: 5px;
    flex: none;
    padding: 5px 10px;
    border-radius: var(--pill);
    background: var(--wash);
    color: #9bd0f6;
    font-size: 11.5px;
  }

  @media (min-width: 900px) {
    .file {
      padding: 14px;
    }

    .file.selected {
      background: var(--pressed);
    }
  }
</style>
