import { HttpContext, HttpContextToken, HttpInterceptorFn } from '@angular/common/http';
import { Injectable, computed, inject, signal } from '@angular/core';
import { finalize } from 'rxjs';

/** How long a request runs before the bar shows, so fast calls never flash it. */
export const SHOW_AFTER_MS = 200;

/** Set on a request the progress bar ignores: polling refreshes, not something the user waits for. */
const BACKGROUND = new HttpContextToken<boolean>(() => false);

/** Request context for a background call: http.get(url, { context: background() }). */
export function background(): HttpContext {
  return new HttpContext().set(BACKGROUND, true);
}

/**
 * Counts the API calls in flight; the shell shows a thin bar at the top of
 * the page while any has run for SHOW_AFTER_MS. Nothing is blocked.
 */
@Injectable({ providedIn: 'root' })
export class ProgressService {
  private readonly pending = signal(0);
  /** True SHOW_AFTER_MS after a call starts, until none is left. */
  private readonly late = signal(false);
  private timer: ReturnType<typeof setTimeout> | undefined;

  readonly visible = computed(() => this.late() && this.pending() > 0);

  start(): void {
    this.pending.update((n) => n + 1);
    this.timer ??= setTimeout(() => this.late.set(true), SHOW_AFTER_MS);
  }

  stop(): void {
    this.pending.update((n) => Math.max(0, n - 1));
    if (this.pending() === 0) {
      clearTimeout(this.timer);
      this.timer = undefined;
      this.late.set(false);
    }
  }
}

/** Counts every request in ProgressService, except background() ones. */
export const progressInterceptor: HttpInterceptorFn = (req, next) => {
  if (req.context.get(BACKGROUND)) {
    return next(req);
  }
  const progress = inject(ProgressService);
  progress.start();
  return next(req).pipe(finalize(() => progress.stop()));
};
