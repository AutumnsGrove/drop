<script lang="ts">
  import { bytes } from '../format';
  import { app } from '../state.svelte';

  const alert = $derived(app.alert);
</script>

{#if alert}
  <div class="alert" role="alert">
    {#if alert.kind === 'big'}
      <div class="title">That file is too big</div>
      <p>
        {alert.name} is {bytes(alert.size)}. You can upload files up to {bytes(
          app.settings?.maxFileBytes ?? 0,
        )}.
      </p>
    {:else if alert.kind === 'full'}
      <div class="title">There is no room left</div>
      <p>
        Parcel is holding {bytes(app.settings?.usedBytes ?? 0)} of {bytes(
          app.settings?.totalBytes ?? 0,
        )}. Delete a file to make room.
      </p>
    {:else}
      <div class="title">That did not work</div>
      <p>{alert.message}</p>
    {/if}
    <button type="button" class="pill ok" onclick={() => (app.alert = null)}>OK</button>
  </div>
{/if}

<style>
  .alert {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 16px;
    border-radius: var(--radius);
    background: var(--danger-wash);
  }

  .title {
    font-weight: 600;
    color: var(--danger);
  }

  p {
    margin: 0;
    font-size: 13.5px;
    overflow-wrap: anywhere;
  }

  .ok {
    align-self: flex-start;
    min-height: var(--tap);
  }
</style>
