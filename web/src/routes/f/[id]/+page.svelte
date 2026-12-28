<script lang="ts">
  import { page } from '$app/state';
  import FilesScreen from '../../../lib/components/FilesScreen.svelte';

  const selectedId = $derived(page.params.id);
</script>

<FilesScreen {selectedId} />
