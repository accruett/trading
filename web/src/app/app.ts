import { Component, inject } from '@angular/core';
import { JsonPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { toSignal } from '@angular/core/rxjs-interop';
import { RouterOutlet } from '@angular/router';
import { catchError, of } from 'rxjs';

@Component({
  selector: 'app-root',
  imports: [RouterOutlet, JsonPipe],
  template: `
    <h1>Accruett Trading</h1>
    <pre>{{ status() | json }}</pre>
    <router-outlet />
  `,
})
export class App {
  private readonly http = inject(HttpClient);
  protected readonly status = toSignal(
    this.http.get('/api/v1/system/status').pipe(catchError((e) => of({ error: e.message }))),
  );
}
