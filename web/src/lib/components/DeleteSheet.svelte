<script lang="ts">
  import { tick } from 'svelte';
  import { app } from '../state.svelte';

  // The delete confirm: a bottom sheet on a phone, a centred dialog on a computer. It opens with
  // focus on "Keep it", closes on Escape or the scrim, and keeps Tab inside.
  const file = $derived(app.deleting);
  let sheet: HTMLElement | undefined = $state();
  let keepButton: HTMLButtonElement | undefined = $state();
  let busy = $state(false);

  $effect(() => {
    if (file) {
      void tick().then(() => keepButton?.focus());
    }
  });

  async function confirm() {
    if (busy) return;
    busy = true;
    try {
      await app.confirmDelete();
    } finally {
      busy = false;
    }
  }

  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault();
      app.cancelDelete();
      return;
    }
    if (e.key !== 'Tab' || !sheet) return;
    const buttons = [...sheet.querySelectorAll<HTMLButtonElement>('button:not([disabled])')];
    if (buttons.length === 0) return;
    const first = buttons[0];
    const last = buttons[buttons.length - 1];
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault();
      first.focus();
    }
  }
</script>

{#if file}
  <div class="scrim" role="presentation" onclick={() => app.cancelDelete()}></div>
  <div
    class="sheet"
    role="dialog"
    aria-modal="true"
    aria-labelledby="delete-title"
    aria-describedby="delete-text"
    tabindex="-1"
    bind:this={sheet}
    onkeydown={onKeydown}
  >
    <span class="grab" aria-hidden="true"></span>
    <h2 id="delete-title">Delete this file?</h2>
    <p id="delete-text">
      {file.name} is removed from your server and any shared link stops working. You cannot undo this.
    </p>
    <button
      type="button"
      class="pill accent"
      bind:this={keepButton}
      onclick={() => app.cancelDelete()}
    >
      Keep it
    </button>
    <button type="button" class="pill danger raised" disabled={busy} onclick={confirm}>
      Delete
    </button>
  </div>
{/if}

<style>
  .scrim {
    position: fixed;
    inset: 0;
    background: var(--scrim);
    z-index: 20;
  }

  .sheet {
    position: fixed;
    left: 0;
    right: 0;
    bottom: 0;
    z-index: 21;
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 10px 20px calc(24px + env(safe-area-inset-bottom));
    background: var(--card);
    border-radius: 24px 24px 0 0;
  }

  .grab {
    width: 40px;
    height: 4px;
    border-radius: 9px;
    background: var(--pressed);
    align-self: center;
  }

  h2 {
    margin: 6px 0 0;
    font: 600 22px var(--display);
  }

  p {
    margin: 0;
    font-size: 14px;
    color: var(--dim);
    overflow-wrap: anywhere;
  }

  .sheet :global(.pill) {
    align-self: stretch;
  }

  @media (min-width: 900px) {
    .sheet {
      left: 50%;
      top: 50%;
      bottom: auto;
      right: auto;
      width: min(420px, calc(100vw - 32px));
      transform: translate(-50%, -50%);
      padding: 20px 20px 24px;
      border-radius: 24px;
    }

    .grab {
      display: none;
    }

    h2 {
      margin-top: 0;
    }
  }
</style>
