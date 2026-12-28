<script lang="ts">
  import '../app.css';
  import { onMount } from 'svelte';
  import { app } from '../lib/state.svelte';

  let { children } = $props();

  onMount(() => {
    void app.load();
    const timer = setInterval(() => app.tick(), 30_000);
    return () => clearInterval(timer);
  });
</script>

{@render children()}
