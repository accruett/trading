import { Routes } from '@angular/router';

import { authGuard } from './core/auth/auth.guard';
import { navRoutes } from './layout/nav';
import { Shell } from './layout/shell';

export const routes: Routes = [
  { path: 'login', loadComponent: () => import('./pages/login/login').then((m) => m.Login) },
  {
    // Everything except /login is inside the shell and needs a logged-in user.
    // The pages come from the sidebar list (layout/nav.ts).
    path: '',
    component: Shell,
    canActivate: [authGuard],
    children: navRoutes(),
  },
  {
    // OAuth consent: an app (Claude) asks to read this user's data over MCP.
    path: 'connect',
    canActivate: [authGuard],
    loadComponent: () => import('./pages/connect/connect').then((m) => m.Connect),
  },
  { path: '**', redirectTo: '' },
];
