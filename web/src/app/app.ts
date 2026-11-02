import { Component } from '@angular/core';
import { RouterOutlet } from '@angular/router';

/** Root component; the layout lives in Shell (logged in) or Login. */
@Component({
  selector: 'app-root',
  imports: [RouterOutlet],
  template: `<router-outlet />`,
})
export class App {}
