import {
  Component,
  DestroyRef,
  ElementRef,
  afterNextRender,
  afterRenderEffect,
  inject,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { finalize } from 'rxjs';

import { AssistantService } from '../../core/assistant/assistant.service';
import { apiError } from '../../ui/api-error';
import { MarkdownPipe } from '../../ui/markdown/markdown.pipe';

/** One question of this panel session and what came back. */
interface Exchange {
  question: string;
  answer?: string;
  error?: string;
}

/**
 * The Assistant, docked on the right over any page. The shell shows it and
 * keeps it alive across pages; it only says when the user closes it.
 */
@Component({
  selector: 'app-assistant-panel',
  templateUrl: './assistant-panel.html',
  styleUrl: './assistant-panel.scss',
  host: { role: 'complementary', 'aria-label': 'Assistant' },
  imports: [MarkdownPipe],
})
export class AssistantPanel {
  readonly closed = output<void>();

  private readonly assistant = inject(AssistantService);
  private readonly destroyRef = inject(DestroyRef);
  private readonly input = viewChild.required<ElementRef<HTMLTextAreaElement>>('input');
  private readonly thread = viewChild.required<ElementRef<HTMLElement>>('thread');

  protected readonly question = signal('');
  protected readonly asking = signal(false);
  protected readonly exchanges = signal<Exchange[]>([]);
  protected readonly suggestions = [
    'Is my feed up?',
    'Any errors in the last hour?',
    'Are all services running?',
  ];

  constructor() {
    // The shell creates the panel when it opens: put the cursor in the box.
    afterNextRender(() => this.input().nativeElement.focus());
    // Keep the newest message in view.
    afterRenderEffect(() => {
      this.exchanges();
      this.asking();
      const el = this.thread().nativeElement;
      el.scrollTop = el.scrollHeight;
    });
  }

  /** Enter sends; Shift+Enter keeps its new line. */
  protected onKeydown(event: KeyboardEvent): void {
    if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
      event.preventDefault();
      this.send();
    }
  }

  /** Sends what is in the box. */
  protected send(): void {
    this.ask(this.question().trim());
  }

  /** Asks one question, from the box or a suggestion. */
  protected ask(question: string): void {
    if (!question || this.asking()) {
      return;
    }
    this.exchanges.update((list) => [...list, { question }]);
    this.question.set('');
    this.asking.set(true);
    this.assistant
      .ask(question)
      // Closing the panel cancels the request; trader then stops the loop.
      .pipe(
        takeUntilDestroyed(this.destroyRef),
        finalize(() => this.asking.set(false)),
      )
      .subscribe({
        next: (answer) => this.finish({ answer }),
        error: (err: unknown) =>
          this.finish({ error: apiError(err, 'The assistant could not answer') }),
      });
  }

  /** Fills in the reply of the newest exchange, the one waiting. */
  private finish(reply: Pick<Exchange, 'answer' | 'error'>): void {
    this.exchanges.update((list) => [...list.slice(0, -1), { ...list[list.length - 1], ...reply }]);
  }
}
