import { DatePipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { Component, inject, signal } from '@angular/core';

import { apiError } from '../../ui/api-error';
import { Loading } from '../../ui/loading';
import { PageHeader } from '../../ui/page-header';
import { ConnectedApp, ConnectedAppsService } from './connected-apps.service';

/** /settings/apps: the apps connected over OAuth, each with a Disconnect button. */
@Component({
  selector: 'app-connected-apps',
  imports: [DatePipe, Loading, PageHeader],
  templateUrl: './connected-apps.html',
  styleUrl: './connected-apps.scss',
})
export class ConnectedApps {
  private readonly svc = inject(ConnectedAppsService);

  /** undefined until loaded */
  protected readonly apps = signal<ConnectedApp[] | undefined>(undefined);
  /** The server has no PUBLIC_URL, so no app can connect. */
  protected readonly off = signal(false);
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  /** What to paste into Claude as the connector's URL. */
  protected readonly mcpUrl = `${window.location.origin}/api/v1/mcp`;

  constructor() {
    this.load();
  }

  disconnect(app: ConnectedApp): void {
    if (!confirm(`Disconnect ${app.name}? It must be approved again to reconnect.`)) {
      return;
    }
    this.busy.set(true);
    this.error.set('');
    this.svc.disconnect(app.client_id).subscribe({
      next: () => {
        this.busy.set(false);
        // Gone at once, even if the reload fails.
        this.apps.update((list) => list?.filter((a) => a.client_id !== app.client_id));
        this.load();
      },
      error: (err: unknown) => {
        this.busy.set(false);
        this.error.set(apiError(err, 'Disconnect failed'));
      },
    });
  }

  private load(): void {
    this.svc.list().subscribe({
      next: (apps) => this.apps.set(apps),
      error: (err: unknown) => {
        if (err instanceof HttpErrorResponse && err.status === 404) {
          this.off.set(true);
          return;
        }
        this.error.set(apiError(err, 'Failed to load connected apps'));
      },
    });
  }
}
