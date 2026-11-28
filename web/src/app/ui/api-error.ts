import { HttpErrorResponse } from '@angular/common/http';

/** The API's {"error": "..."} message, or a generic one. */
export function apiError(err: unknown, fallback = 'Request failed'): string {
  if (err instanceof HttpErrorResponse) {
    return (err.error as { error?: string } | null)?.error ?? fallback;
  }
  return fallback;
}
