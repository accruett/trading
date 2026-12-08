import { HttpErrorResponse, HttpInterceptorFn } from '@angular/common/http';
import { inject } from '@angular/core';
import { Router } from '@angular/router';
import { catchError, throwError } from 'rxjs';

import { AuthService } from './auth.service';

/**
 * When any API call returns 401 (session expired or logged out elsewhere),
 * forget the user and go to /login, which brings the user back to the same
 * page (with its query, e.g. an OAuth request on /connect) after login. /auth/me and /auth/login are skipped: the
 * guard and the login page handle their own 401s.
 */
export const authInterceptor: HttpInterceptorFn = (req, next) => {
  const auth = inject(AuthService);
  const router = inject(Router);
  return next(req).pipe(
    catchError((err: unknown) => {
      if (
        err instanceof HttpErrorResponse &&
        err.status === 401 &&
        !req.url.endsWith('/auth/me') &&
        !req.url.endsWith('/auth/login')
      ) {
        auth.user.set(null);
        void router.navigate(['/login'], { queryParams: { returnUrl: router.url } });
      }
      return throwError(() => err);
    }),
  );
};
