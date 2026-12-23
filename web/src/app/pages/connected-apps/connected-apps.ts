import { DatePipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { Component, inject, signal } from '@angular/core';

import { apiError } from '../../ui/api-error';
import { Feedback } from '../../ui/feedback';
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
  private readonly feedback = inject(Feedback);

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
    this.feedback
      .confirm({
        title: `Disconnect ${app.name}?`,
        text: 'It can no longer read your trading data, and must be approved again to reconnect.',
        action: 'Disconnect',
        danger: true,
      })
      .subscribe(() => this.remove(app));
  }

  private remove(app: ConnectedApp): void {
    this.busy.set(true);
    this.svc.disconnect(app.client_id).subscribe({
      next: () => {
        this.busy.set(false);
        // Gone at once, even if the reload fails.
        this.apps.update((list) => list?.filter((a) => a.client_id !== app.client_id));
        this.feedback.success(`Disconnected ${app.name}.`);
        this.load();
      },
      error: (err: unknown) => {
        this.busy.set(false);
        this.feedback.error(apiError(err, 'Disconnect failed'));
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
