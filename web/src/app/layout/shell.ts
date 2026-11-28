import { Component, inject } from '@angular/core';
import { Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';

import { AuthService } from '../core/auth/auth.service';
import { NAV } from './nav';

/** Layout for every logged-in page: the sidebar from NAV, then the page. */
@Component({
  selector: 'app-shell',
  imports: [RouterOutlet, RouterLink, RouterLinkActive],
  templateUrl: './shell.html',
  styleUrl: './shell.scss',
})
export class Shell {
  protected readonly auth = inject(AuthService);
  protected readonly nav = NAV;
  private readonly router = inject(Router);

  logout(): void {
    // Go to /login even if the call fails: the session is gone or unusable either way.
    this.auth.logout().subscribe({
      complete: () => void this.router.navigate(['/login']),
      error: () => {
        this.auth.user.set(null);
        void this.router.navigate(['/login']);
      },
    });
  }
}
