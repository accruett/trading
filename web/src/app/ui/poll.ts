import { Signal } from '@angular/core';
import { toObservable, toSignal } from '@angular/core/rxjs-interop';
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
  return toSignal(every(request, ms));
}

/**
 * Like poll, with request(params()): when params changes, polling starts over
 * at once with the new value (a filter the user just changed).
 */
export function pollWith<P, T>(
  params: Signal<P>,
  request: (p: P) => Observable<T>,
  ms: number,
): Signal<Polled<T> | undefined> {
  return toSignal(toObservable(params).pipe(switchMap((p) => every(() => request(p), ms))));
}

/** request now and every ms, each result (or error) as a Polled. */
function every<T>(request: () => Observable<T>, ms: number): Observable<Polled<T>> {
  return timer(0, ms).pipe(
    switchMap(() =>
      request().pipe(
        map((data): Polled<T> => ({ data })),
        catchError((err: unknown) => of<Polled<T>>({ error: apiError(err) })),
      ),
    ),
  );
}
