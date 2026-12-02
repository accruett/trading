import { Component, inject, signal } from '@angular/core';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';

import { AuthService } from '../core/auth/auth.service';
import { ProgressService } from '../core/progress/progress';
import { NAV } from './nav';

/** Layout for every logged-in page: the progress bar, the sidebar from NAV, then the page. */
@Component({
  selector: 'app-shell',
  imports: [RouterOutlet, RouterLink, RouterLinkActive, MatProgressBarModule],
  templateUrl: './shell.html',
  styleUrl: './shell.scss',
})
export class Shell {
  protected readonly auth = inject(AuthService);
  protected readonly progress = inject(ProgressService);
  protected readonly nav = NAV;
  protected readonly loggingOut = signal(false);
  private readonly router = inject(Router);

  logout(): void {
    // Go to /login even if the call fails: the session is gone or unusable either way.
    this.loggingOut.set(true);
    this.auth.logout().subscribe({
      complete: () => void this.router.navigate(['/login']),
      error: () => {
        this.auth.user.set(null);
        void this.router.navigate(['/login']);
      },
    });
  }
}
