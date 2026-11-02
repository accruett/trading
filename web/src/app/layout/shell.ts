import { Component, inject } from '@angular/core';
import { Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';

import { AuthService } from '../core/auth/auth.service';

/** Layout for every logged-in page: a header with nav and the user, then the page. */
@Component({
  selector: 'app-shell',
  imports: [RouterOutlet, RouterLink, RouterLinkActive],
  template: `
    <header class="shell-header">
      <a class="brand" routerLink="/">Accruett Trading</a>
      <nav>
        <a routerLink="/" routerLinkActive="active" [routerLinkActiveOptions]="{ exact: true }"
          >Home</a
        >
        <a routerLink="/settings/brokers" routerLinkActive="active">Brokers</a>
      </nav>
      <div class="user">
        <span>{{ auth.user()?.email }}</span>
        <button type="button" class="secondary" (click)="logout()">Logout</button>
      </div>
    </header>
    <main class="shell-main">
      <router-outlet />
    </main>
  `,
  styles: `
    :host {
      display: grid;
      grid-template-rows: auto 1fr;
      min-height: 100vh;
    }
    .shell-header {
      display: flex;
      align-items: center;
      gap: 1.5rem;
      padding: 0.75rem 1.5rem;
      background: var(--surface);
      border-bottom: 1px solid var(--border);
    }
    .brand {
      font-weight: 600;
      color: var(--text);
      text-decoration: none;
    }
    nav {
      display: flex;
      gap: 1rem;
      flex: 1;
    }
    nav a {
      color: var(--muted);
      text-decoration: none;
    }
    nav a.active {
      color: var(--accent);
    }
    .user {
      display: flex;
      align-items: center;
      gap: 0.75rem;
      color: var(--muted);
    }
    .shell-main {
      padding: 1.5rem;
      max-width: 960px;
      width: 100%;
      margin: 0 auto;
      box-sizing: border-box;
    }
  `,
})
export class Shell {
  protected readonly auth = inject(AuthService);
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
