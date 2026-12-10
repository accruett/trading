import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';

import { AssistantPanel } from './assistant-panel';

const ASK = '/api/v1/ai/ask';

describe('AssistantPanel', () => {
  let http: HttpTestingController;
  let fixture: ComponentFixture<AssistantPanel>;
  let el: HTMLElement;

  beforeEach(async () => {
    TestBed.configureTestingModule({
      imports: [AssistantPanel],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(AssistantPanel);
    el = fixture.nativeElement as HTMLElement;
    await fixture.whenStable();
  });

  afterEach(() => http.verify());

  const box = () => el.querySelector('textarea') as HTMLTextAreaElement;
  const text = (sel: string) => [...el.querySelectorAll(sel)].map((n) => n.textContent?.trim());

  /** Types into the box and presses a key there. */
  function type(value: string, key = 'Enter', shiftKey = false): void {
    box().value = value;
    box().dispatchEvent(new Event('input'));
    fixture.detectChanges(); // a browser renders between typing and the key press
    box().dispatchEvent(new KeyboardEvent('keydown', { key, shiftKey, cancelable: true }));
    fixture.detectChanges();
  }

  it('focuses the box when it opens', () => {
    expect(document.activeElement).toBe(box());
  });

  it('sends on Enter, shows the question at once, then the answer', () => {
    type('  is my feed up? ');
    const req = http.expectOne(ASK);
    expect(req.request.method).toBe('POST');
    expect(req.request.body).toEqual({ question: 'is my feed up?' });
    expect(text('.question')).toEqual(['is my feed up?']);
    expect(text('.thinking')).toEqual(['Thinking…']);
    expect(box().value).toBe('');
    expect(document.activeElement).toBe(box()); // the next question can be typed while waiting
    type('a second question');
    http.expectNone(ASK); // only one question at a time
    expect(box().value).toBe('a second question');

    req.flush({ answer: 'Yes, the feed is up.' });
    fixture.detectChanges();
    expect(text('.answer')).toEqual(['Yes, the feed is up.']);
    expect(text('.thinking')).toEqual([]);
  });

  it('renders the answer as markdown, without scripts or event handlers', () => {
    type('are all services up?');
    http.expectOne(ASK).flush({
      answer: '- **marketd**: up\n\n<script>alert(1)</script><img src="x" onerror="alert(1)">',
    });
    fixture.detectChanges();
    const answer = el.querySelector('.answer') as HTMLElement;
    expect(answer.querySelector('li strong')?.textContent).toBe('marketd');
    expect(answer.querySelector('script')).toBeNull();
    expect(answer.querySelector('img')).toBeNull();
  });

  it('keeps target on links after sanitizing, so they open in a new tab', () => {
    type('docs?');
    http.expectOne(ASK).flush({ answer: '[Kite](https://kite.trade)' });
    fixture.detectChanges();
    expect(el.querySelector('.answer a')?.getAttribute('target')).toBe('_blank');
  });

  it('shows the question as typed, never as markdown', () => {
    type('is **this** bold?');
    expect(text('.question')).toEqual(['is **this** bold?']);
    http.expectOne(ASK).flush({ answer: 'No.' });
  });

  it('keeps Shift+Enter as a new line and never sends an empty question', () => {
    type('line one', 'Enter', true);
    type('   ');
    http.expectNone(ASK);
    expect((el.querySelector('button.send') as HTMLButtonElement).disabled).toBe(true);
  });

  it("shows the API's error and unlocks the box", () => {
    type('is my feed up?');
    http
      .expectOne(ASK)
      .flush({ error: 'the assistant could not answer' }, { status: 500, statusText: 'Error' });
    fixture.detectChanges();
    expect(text('.error')).toEqual(['the assistant could not answer']);
    expect(text('.answer')).toEqual([]);
    expect(text('.thinking')).toEqual([]);
  });

  it('says so when the answer is empty', () => {
    type('is my feed up?');
    http.expectOne(ASK).flush({ answer: '' });
    fixture.detectChanges();
    expect(text('.answer')).toEqual(['No answer.']);
  });

  it('cancels the request when the panel closes', () => {
    type('is my feed up?');
    const req = http.expectOne(ASK);
    fixture.destroy();
    expect(req.cancelled).toBe(true);
  });

  it('asks a suggestion at once, and hides the suggestions after', () => {
    const chip = el.querySelector('button.chip') as HTMLButtonElement;
    chip.click();
    fixture.detectChanges();
    expect(http.expectOne(ASK).request.body).toEqual({ question: chip.textContent?.trim() });
    expect(el.querySelector('button.chip')).toBeNull();
  });

  it('keeps every exchange of the session, in order', () => {
    type('first');
    http.expectOne(ASK).flush({ answer: 'one' });
    fixture.detectChanges();
    type('second');
    http.expectOne(ASK).flush({ answer: 'two' });
    fixture.detectChanges();
    expect(text('.question')).toEqual(['first', 'second']);
    expect(text('.answer')).toEqual(['one', 'two']);
  });

  it('emits closed from the close button', () => {
    let closed = false;
    fixture.componentInstance.closed.subscribe(() => (closed = true));
    (el.querySelector('button.icon') as HTMLButtonElement).click();
    expect(closed).toBe(true);
  });
});
