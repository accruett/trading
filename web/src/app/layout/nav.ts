import { Type } from '@angular/core';
import { Route } from '@angular/router';

import { Planned } from '../ui/planned';

/** Colour family of a page, one per process or area (see --d-* in styles.scss). */
export type Domain = 'market' | 'engine' | 'trader' | 'guardian' | 'backtest' | 'infra';

/** One sidebar entry and the route behind it. */
export interface NavItem {
  label: string;
  /** Route path without the leading slash; '' is the overview. */
  path: string;
  domain: Domain;
  /** The page component. Left out, the item is planned and opens the Planned page. */
  page?: () => Promise<Type<unknown>>;
  /** For a planned item: what it waits for, shown on the Planned page. */
  needs?: string;
}

/** A sidebar heading and its entries. */
export interface NavGroup {
  name: string;
  items: NavItem[];
}

/**
 * The sidebar and the logged-in routes, from one list. A new page is one entry
 * here; give it `page` when it is built.
 */
export const NAV: NavGroup[] = [
  {
    name: 'Home',
    items: [
      {
        label: 'Overview',
        path: '',
        domain: 'trader',
        page: () => import('../pages/overview/overview').then((m) => m.Overview),
      },
    ],
  },
  {
    name: 'Market',
    items: [
      {
        label: 'Quotes',
        path: 'market/quotes',
        domain: 'market',
        page: () => import('../pages/quotes/quotes').then((m) => m.Quotes),
      },
      {
        label: 'Candles',
        path: 'market/candles',
        domain: 'market',
        page: () => import('../pages/candles/candles').then((m) => m.Candles),
      },
      {
        label: 'Instruments',
        path: 'market/instruments',
        domain: 'market',
        page: () => import('../pages/instruments/instruments').then((m) => m.Instruments),
      },
    ],
  },
  {
    name: 'Trading',
    items: [
      {
        label: 'Strategy runs',
        path: 'trading/runs',
        domain: 'engine',
        page: () => import('../pages/strategy-runs/strategy-runs').then((m) => m.StrategyRuns),
      },
      { label: 'Orders', path: 'trading/orders', domain: 'engine', needs: 'the engine' },
      {
        label: 'Positions & P&L',
        path: 'trading/positions',
        domain: 'engine',
        needs: 'the engine',
      },
    ],
  },
  {
    name: 'Research',
    items: [
      {
        label: 'Backtests',
        path: 'research/backtests',
        domain: 'backtest',
        page: () => import('../pages/backtests/backtests').then((m) => m.Backtests),
      },
    ],
  },
  {
    name: 'Safety',
    items: [
      {
        label: 'Kill switch',
        path: 'safety/kill-switch',
        domain: 'guardian',
        needs: 'the guardian',
      },
    ],
  },
  {
    name: 'Observability',
    items: [
      {
        label: 'Logs',
        path: 'observability/logs',
        domain: 'infra',
        page: () => import('../pages/logs/logs').then((m) => m.Logs),
      },
      { label: 'Traces', path: 'observability/traces', domain: 'infra', needs: 'a traces API' },
      {
        label: 'Jobs',
        path: 'observability/jobs',
        domain: 'infra',
        page: () => import('../pages/jobs/jobs').then((m) => m.Jobs),
      },
      {
        label: 'Services',
        path: 'observability/services',
        domain: 'infra',
        page: () => import('../pages/services/services').then((m) => m.Services),
      },
    ],
  },
  {
    name: 'Settings',
    items: [
      {
        label: 'Broker accounts',
        path: 'settings/brokers',
        domain: 'trader',
        page: () =>
          import('../pages/broker-accounts/broker-accounts').then((m) => m.BrokerAccounts),
      },
      {
        label: 'Connected apps',
        path: 'settings/apps',
        domain: 'trader',
        page: () => import('../pages/connected-apps/connected-apps').then((m) => m.ConnectedApps),
      },
    ],
  },
];

/** Each nav item as a child route of the shell; the route data carries the item and its group. */
export function navRoutes(nav: NavGroup[] = NAV): Route[] {
  return nav.flatMap((group) =>
    group.items.map((item): Route => {
      const data = { item, group: group.name };
      return item.page
        ? { path: item.path, loadComponent: item.page, data, title: title(item) }
        : { path: item.path, component: Planned, data, title: title(item) };
    }),
  );
}

function title(item: NavItem): string {
  return `${item.label} · Accruett`;
}
