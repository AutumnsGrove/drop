<script lang="ts">
  import { ArrowLeft, Plus, Search, ArrowUp } from '@lucide/svelte';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { keepWords } from '../format';
  import { app } from '../state.svelte';
  import AlertCard from './AlertCard.svelte';
  import AppHeader from './AppHeader.svelte';
  import DeleteSheet from './DeleteSheet.svelte';
  import FileDetail from './FileDetail.svelte';
  import FileLink from './FileLink.svelte';
  import UploadingCard from './UploadingCard.svelte';

  // The files screen, phone first and two-pane from 900 px (mockups Main, phone-*, desktop, desktop-drag).
  // With selectedId the phone shows one file; on a computer the same route is the list with that file
  // in the aside, so both layouts share this component.
  let { selectedId = undefined }: { selectedId?: string } = $props();

  let input: HTMLInputElement | undefined = $state();

  const selected = $derived(selectedId ? app.files.find((f) => f.id === selectedId) : undefined);
  const asideFile = $derived(selected ?? app.files[0]);
  const shown = $derived(app.filtered);

  // A file that expired while open, was just deleted, or never existed: back to the list.
  $effect(() => {
    if (selectedId && app.ready && !selected) {
      void goto(resolve('/'), { replaceState: true });
    }
  });

  const dropLine = $derived(
    `${app.dragCount === 1 ? '1 file' : `${app.dragCount} files`}, ${keepWords(app.settings?.defaultKeep ?? '7')}`,
  );

  function pick() {
    input?.click();
  }

  function onPicked(e: Event) {
    const el = e.currentTarget as HTMLInputElement;
    if (el.files && el.files.length > 0) void app.upload(el.files);
    el.value = '';
  }

  function hasFiles(e: DragEvent): boolean {
    return !!e.dataTransfer && [...e.dataTransfer.types].includes('Files');
  }

  function onDragEnter(e: DragEvent) {
    if (!hasFiles(e)) return;
    e.preventDefault();
    if (app.dragDepth === 0 && e.dataTransfer) app.dragCount = e.dataTransfer.items.length;
    app.dragDepth += 1;
  }

  function onDragOver(e: DragEvent) {
    if (!hasFiles(e)) return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy';
  }

  function onDragLeave(e: DragEvent) {
    if (!hasFiles(e)) return;
    app.dragDepth = Math.max(0, app.dragDepth - 1);
  }

  function onDrop(e: DragEvent) {
    if (!hasFiles(e)) return;
    e.preventDefault();
    app.dragDepth = 0;
    const files = e.dataTransfer?.files;
    if (files && files.length > 0) void app.upload(files);
  }
</script>

<svelte:window
  ondragenter={onDragEnter}
  ondragover={onDragOver}
  ondragleave={onDragLeave}
  ondrop={onDrop}
/>

<div class={['app', { 'file-open': !!selectedId }]}>
  <div class="frame">
    <AppHeader compact={!!selectedId}>
      <label class="search head-search desk-only">
        <Search size={17} strokeWidth={1.7} aria-hidden="true" />
        <input
          type="text"
          aria-label="Search files"
          placeholder="Search your files"
          bind:value={app.query}
        />
      </label>
    </AppHeader>

    <main class="content">
      {#if selectedId}
        <div class="file-view phone-only">
          <a class="back" href={resolve('/')}>
            <ArrowLeft size={16} strokeWidth={1.7} aria-hidden="true" />Files
          </a>
          <AlertCard />
          {#if selected}
            <FileDetail file={selected} />
          {/if}
        </div>
      {:else}
        <p class="meter meter-phone phone-only">{app.usedLine}</p>
      {/if}

      <div class="body">
        <section class="files" aria-labelledby="files-title">
          <div class="files-head">
            <div>
              <h2 id="files-title" class="files-title">Your files</h2>
              <p class="meter desk-only">{app.usedLine}. Drag files anywhere to upload.</p>
            </div>
            <button type="button" class="pill accent add-file desk-only" onclick={pick}>
              <Plus size={20} strokeWidth={1.7} aria-hidden="true" />Add a file
            </button>
          </div>

          <div class="list">
            <UploadingCard />
            <AlertCard />
            {#if app.loading}
              <p class="quiet">Loading.</p>
            {:else if app.problem}
              <p class="quiet" role="status">{app.problem}</p>
            {:else if app.files.length === 0}
              <div class="empty">
                <h2>Nothing here yet</h2>
                <p>Add a file and it waits on your server until you pick it up somewhere else.</p>
              </div>
            {:else if shown.length === 0}
              <div class="empty">
                <p>No files match that search.</p>
              </div>
            {:else}
              {#each shown as f (f.id)}
                <FileLink file={f} selected={f.id === asideFile?.id} />
              {/each}
            {/if}
          </div>
        </section>

        <aside class="aside desk-only" aria-label="Selected file">
          {#if asideFile}
            <FileDetail file={asideFile} aside />
          {:else}
            <p class="quiet">Pick a file to see it here.</p>
          {/if}
        </aside>
      </div>

      <div class="composer phone-only">
        <label class="search">
          <Search size={17} strokeWidth={1.7} aria-hidden="true" />
          <input
            type="text"
            aria-label="Search files"
            placeholder="Search your files"
            bind:value={app.query}
          />
        </label>
        <button type="button" class="fab" aria-label="Upload a file" onclick={pick}>
          <Plus size={24} strokeWidth={2.2} aria-hidden="true" />
        </button>
      </div>
    </main>
  </div>

  <DeleteSheet />

  {#if app.dragDepth > 0}
    <div class="drop" aria-hidden="true">
      <span class="drop-icon"><ArrowUp size={56} strokeWidth={1.4} aria-hidden="true" /></span>
      <span class="drop-title">Drop to upload</span>
      <span class="drop-line">{dropLine}</span>
    </div>
  {/if}

  <input bind:this={input} onchange={onPicked} hidden type="file" multiple />
</div>

<style>
  .app {
    display: flex;
    flex-direction: column;
    height: 100dvh;
    overflow: hidden;
    background:
      radial-gradient(520px 260px at 4% -60px, rgba(98, 182, 240, 0.1), transparent 70%),
      var(--ground);
  }

  .frame {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 0;
  }

  .content {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 0;
  }

  .meter {
    margin: 0;
    font-size: 12.5px;
    color: var(--dim);
  }

  .meter-phone {
    padding: 0 18px 12px;
  }

  .file-view {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 0;
    overflow-y: auto;
  }

  .back {
    display: inline-flex;
    align-items: center;
    align-self: flex-start;
    gap: 8px;
    min-height: 46px;
    padding: 0 16px;
    color: var(--dim);
    font-size: 13.5px;
    text-decoration: none;
  }

  .body {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 0;
  }

  .files {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 0;
    gap: 10px;
  }

  .files-head {
    display: flex;
    align-items: flex-end;
    justify-content: space-between;
    gap: 12px;
  }

  .files-title {
    position: absolute;
    width: 1px;
    height: 1px;
    margin: 0;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }

  .head-search {
    flex: 1;
  }

  .files-head .meter,
  .add-file {
    display: none;
  }

  .list {
    display: flex;
    flex: 1;
    flex-direction: column;
    gap: 10px;
    min-height: 0;
    overflow-y: auto;
    padding: 0 16px;
  }

  .quiet {
    margin: 0;
    font-size: 14px;
    color: var(--dim);
  }

  .empty {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 130px 28px 0;
    text-align: center;
    color: var(--dim);
  }

  .empty h2 {
    margin: 0;
    font: 600 26px var(--display);
    letter-spacing: -0.4px;
    color: var(--text);
  }

  .empty p {
    margin: 0;
    font-size: 14px;
  }

  .composer {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 12px 16px calc(22px + env(safe-area-inset-bottom));
  }

  .composer .search {
    flex: 1;
  }

  .fab {
    display: flex;
    align-items: center;
    justify-content: center;
    flex: none;
    width: 56px;
    height: 56px;
    border: 0;
    border-radius: 50%;
    background: var(--accent);
    color: var(--ink);
  }

  .drop {
    position: fixed;
    inset: 20px;
    z-index: 30;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 14px;
    padding: 24px;
    border: 2px dashed var(--accent);
    border-radius: 24px;
    background: rgba(11, 17, 24, 0.95);
    text-align: center;
  }

  .drop-icon {
    color: var(--accent);
  }

  .drop-title {
    font: 600 32px var(--display);
  }

  .drop-line {
    font-size: 14px;
    color: var(--dim);
  }

  @media (max-width: 899px) {
    .file-open .body,
    .file-open .composer,
    .file-open .meter-phone {
      display: none;
    }
  }

  @media (min-width: 900px) {
    .frame {
      gap: 20px;
      width: 100%;
      max-width: 1180px;
      margin: 0 auto;
      padding: 20px 32px;
    }

    .files-title {
      position: static;
      width: auto;
      height: auto;
      clip-path: none;
      white-space: normal;
      font: 600 30px var(--display);
      letter-spacing: -0.4px;
    }

    .files-head .meter {
      display: block;
    }

    .add-file {
      display: inline-flex;
    }

    .body {
      flex-direction: row;
      gap: 20px;
    }

    .list {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      align-content: start;
      gap: 12px;
      padding: 0;
    }

    .list > :global(.card),
    .list > :global(.alert),
    .list > .empty,
    .list > .quiet {
      grid-column: 1 / -1;
    }

    .empty {
      padding-top: 80px;
    }

    .aside {
      flex: none;
      width: 340px;
      padding: 18px;
      overflow-y: auto;
      border-radius: var(--radius);
      background: var(--card);
    }
  }
</style>
