<script lang="ts">
  import { bytes, percent } from '../format';
  import { app } from '../state.svelte';

  const job = $derived(app.job);
  const done = $derived(job ? percent(job.loaded, job.total) : 0);
</script>

{#if job}
  <div class="card upload">
    <div class="row">
      <div class="who">
        <div class="name">{job.name}</div>
        <div class="line">Uploading, {bytes(job.loaded)} of {bytes(job.total)}</div>
      </div>
      <button type="button" class="pill stop" onclick={() => app.stopUpload()}>Stop</button>
    </div>
    <div
      class="track"
      role="progressbar"
      aria-label="Upload progress"
      aria-valuemin="0"
      aria-valuemax="100"
      aria-valuenow={done}
    >
      <div class="fill" style={`width:${done}%`}></div>
    </div>
    <p class="note">Keep this page open until it finishes.</p>
  </div>
{/if}

<style>
  .upload {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 16px;
  }

  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }

  .who {
    min-width: 0;
  }

  .name {
    font-weight: 500;
    overflow-wrap: anywhere;
  }

  .line {
    font-size: 12.5px;
    color: var(--dim);
  }

  .stop {
    min-height: var(--tap);
    flex: none;
  }

  .note {
    margin: 0;
    font-size: 12.5px;
    color: var(--dim);
  }
</style>
