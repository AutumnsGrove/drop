// The app's one store: the file list, the settings, the upload in flight and the delete sheet. It
// talks only to lib/api and is shared by every screen.
import {
  ApiError,
  askUpdate,
  createShare,
  deleteFile,
  describeUpdate,
  getSettings,
  listFiles,
  setDefaultKeep,
  setKeep,
  setSharePassword,
  stopSharing,
  updateState,
  uploadFile,
  type FileRecord,
  type Keep,
  type Settings,
  type ShareInfo,
  type UpdateState,
} from './api';
import { bytes } from './format';

export type Alert =
  | { kind: 'big'; name: string; size: number }
  | { kind: 'full' }
  | { kind: 'failed'; message: string };

export type Job = { ticket: number; name: string; loaded: number; total: number; stop: () => void };

class App {
  files = $state<FileRecord[]>([]);
  settings = $state<Settings | null>(null);
  updates = $state<UpdateState | undefined>(undefined);
  loading = $state(true);
  ready = $state(false);
  problem = $state('');
  updateProblem = $state('');
  updatesBusy = $state(false);
  query = $state('');
  job = $state<Job | null>(null);
  alert = $state<Alert | null>(null);
  deleting = $state<FileRecord | null>(null);
  dragDepth = $state(0);
  dragCount = $state(0);
  clock = $state(Date.now());
  skew = 0;
  // Uploads run one at a time, in order: picking or dropping more files queues them behind the one
  // in flight, so there is always exactly one job row and Stop always means the current upload.
  private queue: File[] = [];
  private draining = false;
  private ticket = 0;

  /** Unix seconds on the server's clock, so expiry words do not depend on the phone's time. */
  now = $derived(Math.floor(this.clock / 1000));

  filtered = $derived.by(() => {
    const q = this.query.trim().toLowerCase();
    if (!q) return this.files;
    return this.files.filter((f) => f.name.toLowerCase().includes(q));
  });

  usedLine = $derived(
    this.settings
      ? `${bytes(this.settings.usedBytes)} of ${bytes(this.settings.totalBytes)} used`
      : '',
  );

  updatesLine = $derived(
    this.updateProblem || (this.updates ? describeUpdate(this.updates) : 'Loading.'),
  );

  async load() {
    try {
      await this.refresh();
      this.updates = await updateState();
    } catch {
      this.problem = 'Could not reach the server.';
    } finally {
      this.loading = false;
      this.ready = true;
    }
  }

  async refresh() {
    const [list, settings] = await Promise.all([listFiles(), getSettings()]);
    this.skew = list.now * 1000 - Date.now();
    this.tick();
    this.files = list.files;
    this.settings = settings;
    this.problem = '';
  }

  tick() {
    this.clock = Date.now() + this.skew;
  }

  async askUpdate(what: 'check' | 'apply') {
    if (this.updatesBusy) return;
    this.updatesBusy = true;
    this.updateProblem = '';
    try {
      await askUpdate(what);
      this.updates = await updateState();
    } catch {
      this.updateProblem = 'Could not send the update request.';
    } finally {
      this.updatesBusy = false;
    }
  }

  upload(picked: FileList | File[]) {
    if (!this.draining) this.alert = null;
    this.queue.push(...Array.from(picked));
    void this.drain();
  }

  private async drain() {
    if (this.draining) return;
    this.draining = true;
    try {
      while (this.queue.length > 0) {
        const file = this.queue.shift();
        if (!file) break;
        const stop = await this.uploadOne(file);
        if (stop) {
          this.queue = [];
          return;
        }
      }
    } finally {
      this.job = null;
      this.draining = false;
    }
  }

  // One file at a time. Returns true when the queue should stop: Stop was pressed, or a file was
  // refused and the alert explains why.
  private async uploadOne(file: File): Promise<boolean> {
    const settings = this.settings;
    if (settings && file.size > settings.maxFileBytes) {
      this.alert = { kind: 'big', name: file.name, size: file.size };
      return true;
    }
    if (settings && settings.usedBytes + file.size > settings.totalBytes) {
      this.alert = { kind: 'full' };
      return true;
    }
    const ticket = ++this.ticket;
    const handle = uploadFile(file, '', (loaded) => {
      if (this.job?.ticket === ticket) this.job.loaded = loaded;
    });
    this.job = { ticket, name: file.name, loaded: 0, total: file.size, stop: () => handle.abort() };
    try {
      await handle.promise;
    } catch (err) {
      this.job = null;
      if (err instanceof ApiError && err.code === 'aborted') return true;
      if (err instanceof ApiError && err.code === 'too_large') {
        this.alert = { kind: 'big', name: file.name, size: file.size };
      } else if (err instanceof ApiError && err.code === 'full') {
        this.alert = { kind: 'full' };
      } else {
        this.alert = { kind: 'failed', message: 'That upload did not finish. Try again.' };
      }
      return true;
    }
    this.job = null;
    try {
      await this.refresh();
    } catch {
      // the file landed; the next load catches the list up
    }
    return false;
  }

  // Stop cancels the upload in flight and drops anything still queued behind it.
  stopUpload() {
    this.queue = [];
    this.job?.stop();
  }

  async changeKeep(id: string, keep: Keep) {
    try {
      const updated = await setKeep(id, keep);
      const i = this.files.findIndex((f) => f.id === id);
      if (i >= 0) this.files[i] = updated;
    } catch {
      this.alert = { kind: 'failed', message: 'That change did not save. Try again.' };
    }
  }

  async shareFile(id: string) {
    try {
      this.setShare(id, await createShare(id));
    } catch {
      this.alert = { kind: 'failed', message: 'That link was not made. Try again.' };
    }
  }

  async saveSharePassword(id: string, password: string): Promise<boolean> {
    try {
      this.setShare(id, await setSharePassword(id, password));
      return true;
    } catch {
      this.alert = { kind: 'failed', message: 'That password did not save. Try again.' };
      return false;
    }
  }

  async stopShare(id: string) {
    try {
      await stopSharing(id);
      this.setShare(id, null);
    } catch {
      this.alert = { kind: 'failed', message: 'That link is still on. Try again.' };
    }
  }

  private setShare(id: string, share: ShareInfo | null) {
    const i = this.files.findIndex((f) => f.id === id);
    if (i >= 0) this.files[i] = { ...this.files[i], share };
  }

  async changeDefaultKeep(keep: Keep) {
    try {
      this.settings = await setDefaultKeep(keep);
    } catch {
      this.alert = { kind: 'failed', message: 'That change did not save. Try again.' };
    }
  }

  askDelete(file: FileRecord) {
    this.deleting = file;
  }

  cancelDelete() {
    this.deleting = null;
  }

  async confirmDelete() {
    const file = this.deleting;
    if (!file) return;
    try {
      await deleteFile(file.id);
    } catch (err) {
      if (!(err instanceof ApiError && err.status === 404)) {
        this.deleting = null;
        this.alert = { kind: 'failed', message: 'That file was not deleted. Try again.' };
        return;
      }
    }
    this.deleting = null;
    this.files = this.files.filter((f) => f.id !== file.id);
    try {
      await this.refresh();
    } catch {
      // the list is already right
    }
  }
}

export const app = new App();
