import { Signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { Observable, catchError, map, of, switchMap, timer } from 'rxjs';

import { apiError } from './api-error';

/** The latest result of a polled request: the data, or the error message. */
export type Polled<T> = { data: T; error?: undefined } | { data?: undefined; error: string };

/**
 * Calls request now and then every ms, as a signal of the latest result
 * (undefined until the first one). A failed call shows as error and polling
 * carries on. Call it in an injection context (a field initializer).
 */
export function poll<T>(request: () => Observable<T>, ms: number): Signal<Polled<T> | undefined> {
  return toSignal(
    timer(0, ms).pipe(
      switchMap(() =>
        request().pipe(
          map((data): Polled<T> => ({ data })),
          catchError((err: unknown) => of<Polled<T>>({ error: apiError(err) })),
        ),
      ),
    ),
  );
}
