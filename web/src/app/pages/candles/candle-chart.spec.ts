import { toChartData } from './candle-chart';
import { Candle } from './candles.service';

describe('toChartData', () => {
  const candle = (startAt: string, open: number, close: number): Candle => ({
    start_at: startAt,
    open_paise: open,
    high_paise: 102_50,
    low_paise: 99_05,
    close_paise: close,
    volume: 1200,
    forming: false,
  });

  it('orders oldest first, in rupees, at IST times read as UTC', () => {
    const data = toChartData(
      [
        candle('2026-11-25T03:46:00Z', 100_00, 99_00),
        candle('2026-11-25T03:45:00Z', 100_00, 101_00),
      ],
      { up: 'green', down: 'red' },
    );
    // 03:45 UTC is 09:15 IST: the chart's "UTC" clock shows 09:15.
    expect(data.price.map((p) => new Date(p.time * 1000).toISOString())).toEqual([
      '2026-11-25T09:15:00.000Z',
      '2026-11-25T09:16:00.000Z',
    ]);
    expect(data.price[0]).toEqual({
      time: data.price[0].time,
      open: 100,
      high: 102.5,
      low: 99.05,
      close: 101,
    });
    expect(data.volume.map((v) => [v.value, v.color])).toEqual([
      [1200, 'green'],
      [1200, 'red'],
    ]);
  });

  it('puts a day candle at midnight of its IST date', () => {
    const [p] = toChartData([candle('2026-11-24T18:30:00Z', 100_00, 100_00)], {
      up: 'green',
      down: 'red',
    }).price;
    expect(new Date(p.time * 1000).toISOString()).toBe('2026-11-25T00:00:00.000Z');
  });
});
