import { Routes } from '@angular/router';

import { authGuard } from './core/auth/auth.guard';
import { navRoutes } from './layout/nav';
import { Shell } from './layout/shell';

export const routes: Routes = [
  { path: 'login', loadComponent: () => import('./pages/login/login').then((m) => m.Login) },
  {
    // Everything except /login is inside the shell and needs a logged-in user.
    // Sidebar pages come from layout/nav.ts; a page opened from another page is listed here.
    path: '',
    component: Shell,
    canActivate: [authGuard],
    children: [
      ...navRoutes(),
      {
        path: 'trading/runs/new',
        title: 'New strategy run · Accruett',
        loadComponent: () =>
          import('./pages/strategy-runs/strategy-run-form/strategy-run-form').then(
            (m) => m.StrategyRunForm,
          ),
      },
      {
        path: 'trading/runs/:id', // after new, which it would match too
        title: 'Strategy run · Accruett',
        loadComponent: () =>
          import('./pages/strategy-runs/strategy-run-detail/strategy-run-detail').then(
            (m) => m.StrategyRunDetail,
          ),
      },
      {
        path: 'research/backtests/new',
        title: 'New backtest · Accruett',
        loadComponent: () =>
          import('./pages/backtests/backtest-form/backtest-form').then((m) => m.BacktestForm),
      },
      {
        path: 'research/backtests/:id', // after new, which it would match too
        title: 'Backtest · Accruett',
        loadComponent: () =>
          import('./pages/backtests/backtest-detail/backtest-detail').then((m) => m.BacktestDetail),
      },
      {
        path: 'research/backtests/:id/edit',
        title: 'Edit backtest · Accruett',
        loadComponent: () =>
          import('./pages/backtests/backtest-form/backtest-form').then((m) => m.BacktestForm),
      },
    ],
  },
  {
    // OAuth consent: an app (Claude) asks to read this user's data over MCP.
    path: 'connect',
    canActivate: [authGuard],
    loadComponent: () => import('./pages/connect/connect').then((m) => m.Connect),
  },
  { path: '**', redirectTo: '' },
];
