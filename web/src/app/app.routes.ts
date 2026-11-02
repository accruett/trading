import { Routes } from '@angular/router';

import { authGuard } from './core/auth/auth.guard';
import { Shell } from './layout/shell';
import { Home } from './pages/home/home';

export const routes: Routes = [
  { path: 'login', loadComponent: () => import('./pages/login/login').then((m) => m.Login) },
  {
    // Everything except /login is inside the shell and needs a logged-in user.
    path: '',
    component: Shell,
    canActivate: [authGuard],
    children: [
      { path: '', component: Home },
      {
        path: 'settings/brokers',
        loadComponent: () =>
          import('./pages/broker-accounts/broker-accounts').then((m) => m.BrokerAccounts),
      },
    ],
  },
  { path: '**', redirectTo: '' },
];
