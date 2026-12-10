import { NgTemplateOutlet } from '@angular/common';
import { Component, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatTooltipModule } from '@angular/material/tooltip';
import { NavigationEnd, Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { filter } from 'rxjs';

import { AuthService } from '../core/auth/auth.service';
import { ProgressService } from '../core/progress/progress';
import { AssistantPanel } from './assistant/assistant-panel';
import { NAV } from './nav';

/**
 * Layout for every logged-in page: the progress bar, the sidebar from NAV, then the page.
 * On narrow screens the sidebar is a drawer behind the top bar's menu button.
 */
@Component({
  selector: 'app-shell',
  imports: [
    NgTemplateOutlet,
    RouterOutlet,
    RouterLink,
    RouterLinkActive,
    MatProgressBarModule,
    AssistantPanel,
    MatTooltipModule,
  ],
  templateUrl: './shell.html',
  styleUrl: './shell.scss',
  host: {
    '(document:keydown.escape)': 'closeOverlays($event)',
    '(document:keydown.control.k)': 'toggleAssistant($event)',
    '(document:keydown.meta.k)': 'toggleAssistant($event)',
  },
})
export class Shell {
  protected readonly auth = inject(AuthService);
  protected readonly progress = inject(ProgressService);
  protected readonly nav = NAV;
  protected readonly loggingOut = signal(false);
  /** The drawer on narrow screens; ignored by the always-visible sidebar on wide ones. */
  protected readonly menuOpen = signal(false);
  /** The Assistant panel; it stays open while the user moves between pages. */
  protected readonly assistantOpen = signal(false);
  private readonly router = inject(Router);

  constructor() {
    // Picking a page closes the drawer.
    this.router.events
      .pipe(
        filter((e) => e instanceof NavigationEnd),
        takeUntilDestroyed(),
      )
      .subscribe(() => this.menuOpen.set(false));
  }

  /** Esc closes whatever is over the page: the phone drawer and the Assistant. */
  protected closeOverlays(event: Event): void {
    if (event.defaultPrevented) {
      return; // a Material select or autocomplete already closed itself on this Esc
    }
    this.menuOpen.set(false);
    this.assistantOpen.set(false);
  }

  /** Ctrl+K (⌘K on a Mac) opens or closes the Assistant from any page. */
  protected toggleAssistant(event: Event): void {
    event.preventDefault(); // otherwise the browser focuses its own search bar
    this.assistantOpen.update((open) => !open);
  }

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
