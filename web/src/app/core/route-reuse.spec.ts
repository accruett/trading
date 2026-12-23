import { Component, inject } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, RouteReuseStrategy, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';

import { RouteReuse } from './route-reuse';

@Component({ template: '' })
class Page {
  readonly id = inject(ActivatedRoute).snapshot.paramMap.get('id');
}

describe('RouteReuse', () => {
  it('builds the page anew for another id, not for another query', async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: ':id/edit', component: Page }]),
        { provide: RouteReuseStrategy, useClass: RouteReuse },
      ],
    });
    const harness = await RouterTestingHarness.create();
    const five = await harness.navigateByUrl('/5/edit', Page);
    expect(await harness.navigateByUrl('/5/edit?x=1', Page)).toBe(five);
    expect((await harness.navigateByUrl('/3/edit', Page)).id).toBe('3');
  });
});
