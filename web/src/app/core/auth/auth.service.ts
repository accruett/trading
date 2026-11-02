import { HttpClient } from '@angular/common/http';
import { Injectable, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';

import { User } from './user';

/** Holds the current user and talks to the /api/v1/auth endpoints. */
@Injectable({ providedIn: 'root' })
export class AuthService {
  private readonly http = inject(HttpClient);

  /** The logged-in user, or null when not logged in (or not yet checked). */
  readonly user = signal<User | null>(null);

  /** Asks the server who the session cookie belongs to. Errors with 401 if nobody. */
  me(): Observable<User> {
    return this.http.get<User>('/api/v1/auth/me').pipe(tap((u) => this.user.set(u)));
  }

  login(email: string, password: string): Observable<User> {
    return this.http
      .post<User>('/api/v1/auth/login', { email, password })
      .pipe(tap((u) => this.user.set(u)));
  }

  logout(): Observable<void> {
    return this.http.post<void>('/api/v1/auth/logout', null).pipe(tap(() => this.user.set(null)));
  }
}
