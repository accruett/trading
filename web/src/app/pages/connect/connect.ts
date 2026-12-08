import { Component, inject, signal } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';

import { AuthService } from '../../core/auth/auth.service';
import { apiError } from '../../ui/api-error';
import { ConnectService } from './connect.service';

/** /connect: the OAuth consent page; an app asks to read this user's data. */
@Component({
  selector: 'app-connect',
  imports: [RouterLink],
  templateUrl: './connect.html',
  styleUrl: './connect.scss',
})
export class Connect {
  private readonly service = inject(ConnectService);
  private readonly query = inject(ActivatedRoute).snapshot.queryParams;

  protected readonly user = inject(AuthService).user;
  protected readonly clientName = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);

  constructor() {
    this.service.check(this.query).subscribe({
      next: (r) => this.clientName.set(r.client_name),
      error: (err: unknown) => this.error.set(apiError(err, 'Cannot check this request')),
    });
  }

  approve(): void {
    this.busy.set(true);
    this.error.set('');
    this.service.approve(this.query).subscribe({
      // Leaves the app for the client's callback; the URL is built by the
      // server from the known client's redirect URL, never taken from the page.
      // busy stays true: the page is leaving, and a second click would issue a second code.
      next: (r) => window.location.assign(r.redirect),
      error: (err: unknown) => {
        this.busy.set(false);
        this.error.set(apiError(err, 'Approve failed'));
      },
    });
  }
}
