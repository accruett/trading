// Test helpers for ui/feedback: its toasts and dialogs are outside the component.

import { vi } from 'vitest';

/** The text of the toast shown now; '' without one. */
export function toast(): string {
  return document.querySelector('mat-snack-bar-container')?.textContent ?? '';
}

/** Clicks the open confirm dialog's button with that label and waits until it has closed. */
export async function answerConfirm(label: string): Promise<void> {
  const button = await vi.waitFor(() => {
    const buttons = document.querySelectorAll<HTMLButtonElement>('mat-dialog-actions button');
    const found = [...buttons].find((b) => b.textContent?.trim() === label);
    if (!found) {
      throw new Error(`no confirm dialog with a "${label}" button`);
    }
    return found;
  });
  button.click();
  await vi.waitFor(() => {
    if (document.querySelector('mat-dialog-container')) {
      throw new Error('the confirm dialog is still open');
    }
  });
}
