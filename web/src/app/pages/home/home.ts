import { JsonPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { Component, inject } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { catchError, of } from 'rxjs';

/** Landing page: shows the system and ticker status from the API. */
@Component({
  selector: 'app-home',
  imports: [JsonPipe],
  template: `
    <h1>System status</h1>
    <pre class="card">{{ status() | json }}</pre>
    <h2>Ticker</h2>
    <pre class="card">{{ ticker() | json }}</pre>
  `,
})
export class Home {
  private readonly http = inject(HttpClient);
  protected readonly status = toSignal(
    this.http.get('/api/v1/system/status').pipe(catchError((e: Error) => of({ error: e.message }))),
  );
  protected readonly ticker = toSignal(
    this.http.get('/api/v1/market/ticker').pipe(catchError((e: Error) => of({ error: e.message }))),
  );
}
