<script lang="ts">
  import { ArrowLeft } from '@lucide/svelte';
  import { version } from '$app/env';
  import { resolve } from '$app/paths';
  import type { Keep } from '../../lib/api';
  import AlertCard from '../../lib/components/AlertCard.svelte';
  import AppHeader from '../../lib/components/AppHeader.svelte';
  import { bytes, KEEP_CHOICES } from '../../lib/format';
  import { app } from '../../lib/state.svelte';

  const settings = $derived(app.settings);
  const usedPercent = $derived(
    settings && settings.totalBytes > 0
      ? Math.min(100, Math.round((settings.usedBytes / settings.totalBytes) * 100))
      : 0,
  );
  let busy = $state(false);

  async function pickDefault(value: Keep) {
    if (busy) return;
    busy = true;
    try {
      await app.changeDefaultKeep(value);
    } finally {
      busy = false;
    }
  }
</script>

<div class="app">
  <div class="frame">
    <AppHeader compact />
    <main class="view">
      <a class="back" href={resolve('/')}>
        <ArrowLeft size={16} strokeWidth={1.7} aria-hidden="true" />Files
      </a>
      <h2 class="title">Settings</h2>

      <AlertCard />

      <section class="group" aria-labelledby="default-keep">
        <h3 id="default-keep">New files are kept for</h3>
        <div class="chips" role="group" aria-labelledby="default-keep">
          {#each KEEP_CHOICES as c (c.value)}
            <button
              type="button"
              class="chip"
              aria-pressed={settings?.defaultKeep === c.value}
              disabled={busy}
              onclick={() => pickDefault(c.value)}
            >
              {#if settings?.defaultKeep === c.value}<span class="mark" aria-hidden="true">
                  ✓
                </span>{/if}{c.label}
            </button>
          {/each}
        </div>
      </section>

      <section class="group" aria-labelledby="space">
        <h3 id="space">Space</h3>
        <div class="card space">
          <div class="track" aria-hidden="true">
            <div class="fill" style={`width:${usedPercent}%`}></div>
          </div>
          <p>
            {bytes(settings?.usedBytes ?? 0)} of {bytes(settings?.totalBytes ?? 0)} used. {bytes(
              settings?.maxFileBytes ?? 0,
            )} per file.
          </p>
        </div>
      </section>

      <section class="group" aria-labelledby="updates">
        <h3 id="updates">Updates</h3>
        <div class="card updates">
          <div>
            <p class="what" role="status">{app.updatesLine}</p>
            <p class="build">Build {version}</p>
          </div>
          <div class="acts">
            {#if app.updates?.available?.update_available}
              <button
                type="button"
                class="pill accent small"
                disabled={!app.updates?.installed || app.updates?.pending || app.updatesBusy}
                onclick={() => app.askUpdate('apply')}
              >
                Update
              </button>
            {/if}
            <button
              type="button"
              class="pill small"
              disabled={!app.updates?.installed || app.updatesBusy}
              onclick={() => app.askUpdate('check')}
            >
              Check
            </button>
          </div>
        </div>
      </section>
    </main>
  </div>
</div>

<style>
  .app {
    min-height: 100dvh;
    background:
      radial-gradient(520px 260px at 4% -60px, rgba(98, 182, 240, 0.1), transparent 70%),
      var(--ground);
  }

  .frame {
    display: flex;
    flex-direction: column;
    min-height: 100dvh;
  }

  .view {
    display: flex;
    flex-direction: column;
    gap: 22px;
    padding: 4px 16px 24px;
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

  .title {
    margin: 0;
    font: 600 30px var(--display);
    letter-spacing: -0.4px;
  }

  .group {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  h3 {
    margin: 0;
    font: 600 11px var(--type);
    letter-spacing: 0.12em;
    text-transform: uppercase;
    color: var(--dim);
  }

  .space {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 16px;
  }

  .space p {
    margin: 0;
    font-size: 13px;
    color: var(--dim);
  }

  .updates {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 12px 12px 12px 16px;
  }

  .what {
    margin: 0;
    font-size: 13.5px;
  }

  .build {
    margin: 2px 0 0;
    font-size: 12px;
    color: var(--dim);
  }

  .acts {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 8px;
  }

  .small {
    min-height: var(--tap);
  }

  @media (min-width: 900px) {
    .frame {
      width: 100%;
      max-width: 36rem;
      margin: 0 auto;
      padding: 20px 24px;
    }

    .view {
      padding: 4px 0 24px;
    }

    .back {
      padding: 0;
    }
  }
</style>
