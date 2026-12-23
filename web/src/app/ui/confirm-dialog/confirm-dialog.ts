import { Component, inject } from '@angular/core';
import { MAT_DIALOG_DATA, MatDialogModule } from '@angular/material/dialog';

/** What a confirm dialog asks. */
export interface ConfirmQuestion {
  /** The question, naming what is affected: "Remove ITC?". */
  title: string;
  /** What happens on yes. */
  text: string;
  /** The yes button: the action's verb, not "OK". */
  action: string;
  /** Paints the yes button red, for what deletes or cuts something off. */
  danger?: boolean;
}

/** The dialog Feedback.confirm() opens; closes with true on yes. */
@Component({
  selector: 'app-confirm-dialog',
  imports: [MatDialogModule],
  templateUrl: './confirm-dialog.html',
  styleUrl: './confirm-dialog.scss',
})
export class ConfirmDialog {
  protected readonly question = inject<ConfirmQuestion>(MAT_DIALOG_DATA);
}
