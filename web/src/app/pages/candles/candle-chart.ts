import {
  Component,
  DestroyRef,
  ElementRef,
  afterNextRender,
  effect,
  inject,
  input,
  signal,
  viewChild,
} from '@angular/core';
import {
  CandlestickData,
  CandlestickSeries,
  ColorType,
  HistogramData,
  HistogramSeries,
  IChartApi,
  ISeriesApi,
  UTCTimestamp,
  createChart,
} from 'lightweight-charts';

import { Candle } from './candles.service';

/**
 * IST is UTC+5:30. The chart shows every time as UTC and has no time zone
 * option, so times are shifted by this before charting to read as IST.
 */
const IST_OFFSET_SECONDS = 19800;

/** The chart and its two series, once created. */
interface Series {
  chart: IChartApi;
  price: ISeriesApi<'Candlestick'>;
  volume: ISeriesApi<'Histogram'>;
}

/** Candles (newest first, as the API sends them) as chart data, oldest first, in rupees. */
export function toChartData(
  candles: Candle[],
  colors: { up: string; down: string },
): { price: CandlestickData<UTCTimestamp>[]; volume: HistogramData<UTCTimestamp>[] } {
  const ordered = [...candles].reverse();
  const time = (c: Candle) => (Date.parse(c.start_at) / 1000 + IST_OFFSET_SECONDS) as UTCTimestamp;
  return {
    price: ordered.map((c) => ({
      time: time(c),
      open: c.open_paise / 100,
      high: c.high_paise / 100,
      low: c.low_paise / 100,
      close: c.close_paise / 100,
    })),
    volume: ordered.map((c) => ({
      time: time(c),
      value: c.volume,
      color: c.close_paise >= c.open_paise ? colors.up : colors.down,
    })),
  };
}

/** Candlestick chart with volume of one instrument's candles, times in IST. */
@Component({
  selector: 'app-candle-chart',
  templateUrl: './candle-chart.html',
  styleUrl: './candle-chart.scss',
})
export class CandleChart {
  /** Newest first, as the candles API returns them. */
  readonly candles = input.required<Candle[]>();
  /** Day candles: the time axis shows dates only. */
  readonly daily = input(false);

  private readonly host = viewChild.required<ElementRef<HTMLElement>>('host');
  private readonly series = signal<Series | undefined>(undefined);
  private colors = { up: '', down: '' };

  constructor() {
    const destroyRef = inject(DestroyRef);

    afterNextRender(() => {
      const el = this.host().nativeElement;
      const css = getComputedStyle(el);
      const token = (name: string) => css.getPropertyValue(name).trim();
      const up = token('--ok');
      const down = token('--danger');
      // Volume bars are the candle colours at 40% opacity (tokens are #rrggbb).
      this.colors = { up: `${up}66`, down: `${down}66` };

      const chart = createChart(el, {
        autoSize: true,
        layout: {
          background: { type: ColorType.Solid, color: 'transparent' },
          textColor: token('--muted'),
          fontFamily: token('--mono'),
        },
        grid: {
          vertLines: { color: token('--border-soft') },
          horzLines: { color: token('--border-soft') },
        },
        rightPriceScale: { borderColor: token('--border') },
        timeScale: { borderColor: token('--border'), secondsVisible: false },
      });
      destroyRef.onDestroy(() => chart.remove());

      const price = chart.addSeries(CandlestickSeries, {
        upColor: up,
        downColor: down,
        borderVisible: false,
        wickUpColor: up,
        wickDownColor: down,
        priceFormat: { type: 'price', precision: 2, minMove: 0.01 },
      });
      // Volume on its own scale in the bottom fifth, under the candles.
      const volume = chart.addSeries(HistogramSeries, {
        priceScaleId: 'volume',
        priceFormat: { type: 'volume' },
        lastValueVisible: false,
        priceLineVisible: false,
      });
      chart.priceScale('volume').applyOptions({ scaleMargins: { top: 0.8, bottom: 0 } });
      price.priceScale().applyOptions({ scaleMargins: { top: 0.05, bottom: 0.25 } });

      this.series.set({ chart, price, volume });
    });

    effect(() => {
      const s = this.series();
      if (!s) {
        return;
      }
      const data = toChartData(this.candles(), this.colors);
      s.chart.applyOptions({ timeScale: { timeVisible: !this.daily() } });
      s.price.setData(data.price);
      s.volume.setData(data.volume);
      s.chart.timeScale().fitContent();
    });
  }
}
