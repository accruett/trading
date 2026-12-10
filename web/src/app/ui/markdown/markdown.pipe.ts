import { Pipe, PipeTransform } from '@angular/core';
import { Marked } from 'marked';

/** Text safe to put inside HTML. */
function escapeHtml(text: string): string {
  return text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

/**
 * GitHub-flavoured markdown; breaks: true keeps single line breaks, as Claude
 * writes them. An answer can repeat text from a tool result (a log line, say),
 * so it must not load anything: images show as their alt text, and raw HTML
 * as text. Links open in a new tab, so the panel and its answers stay.
 */
const md = new Marked({
  gfm: true,
  breaks: true,
  renderer: {
    image: ({ text }) => escapeHtml(text),
    html: ({ text }) => escapeHtml(text),
    checkbox: ({ checked }) => (checked ? '☑ ' : '☐ '),
    link({ href, tokens }) {
      const text = this.parser.parseInline(tokens);
      return `<a href="${escapeHtml(href)}" target="_blank" rel="noopener noreferrer">${text}</a>`;
    },
  },
});

/**
 * Markdown to HTML, for [innerHTML] only: Angular sanitizes that binding as
 * well, so event handlers and javascript: links never reach the page.
 */
@Pipe({ name: 'markdown' })
export class MarkdownPipe implements PipeTransform {
  transform(text: string): string {
    return md.parse(text, { async: false });
  }
}
