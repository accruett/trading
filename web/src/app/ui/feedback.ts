import { Injectable, inject } from '@angular/core';
import { MatDialog } from '@angular/material/dialog';
import { MatSnackBar } from '@angular/material/snack-bar';
import { Observable, filter, map } from 'rxjs';

import { ConfirmDialog, ConfirmQuestion } from './confirm-dialog/confirm-dialog';

/** How long a success toast stays up. */
const SUCCESS_MS = 5_000;

/**
 * Tells the user what became of an action, and asks before a risky one.
 * Errors loading a page, or in a form, stay on the page instead.
 */
@Injectable({ providedIn: 'root' })
export class Feedback {
  private readonly toasts = inject(MatSnackBar);
  private readonly dialog = inject(MatDialog);

  /** A toast that goes away by itself. */
  success(text: string): void {
    this.toasts.open(text, undefined, { duration: SUCCESS_MS, panelClass: 'toast-ok' });
  }

  /** A toast that stays until dismissed or replaced, so a failure is not missed. */
  error(text: string): void {
    this.toasts.open(text, 'Dismiss', { politeness: 'assertive', panelClass: 'toast-error' });
  }

  /** Emits once on yes; completes without emitting on cancel. */
  confirm(question: ConfirmQuestion): Observable<void> {
    return this.dialog
      .open<ConfirmDialog, ConfirmQuestion, boolean>(ConfirmDialog, {
        data: question,
        role: 'alertdialog',
        maxWidth: '440px',
      })
      .afterClosed()
      .pipe(
        filter((yes) => yes === true),
        map(() => undefined),
      );
  }
}
