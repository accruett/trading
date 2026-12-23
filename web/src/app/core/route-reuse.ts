import { Injectable } from '@angular/core';
import { ActivatedRouteSnapshot, BaseRouteReuseStrategy } from '@angular/router';

/**
 * Builds a page anew when the :id in its URL changes. By default the router
 * keeps the component, and pages read their id once: a jump through browser
 * history from editing one backtest to another would save over the wrong one.
 */
@Injectable()
export class RouteReuse extends BaseRouteReuseStrategy {
  override shouldReuseRoute(future: ActivatedRouteSnapshot, curr: ActivatedRouteSnapshot): boolean {
    return super.shouldReuseRoute(future, curr) && future.params['id'] === curr.params['id'];
  }
}
