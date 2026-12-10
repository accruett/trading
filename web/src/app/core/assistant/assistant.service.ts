import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { map, Observable } from 'rxjs';

/** Asks the Assistant through POST /api/v1/ai/ask. */
@Injectable({ providedIn: 'root' })
export class AssistantService {
  private readonly http = inject(HttpClient);

  /**
   * Answers one question in a new conversation; the server runs the whole
   * agent loop first, so this can take several seconds. Not a background()
   * call: the progress bar shows while Claude works.
   */
  ask(question: string): Observable<string> {
    return this.http
      .post<{ answer: string }>('/api/v1/ai/ask', { question })
      .pipe(map((res) => res.answer));
  }
}
