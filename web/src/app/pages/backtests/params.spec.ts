import { StrategyField } from './backtests.service';
import { describeParams } from './params';

const FIELDS: StrategyField[] = [
  { name: 'Fast', label: 'Fast SMA', type: 'number', default: 9 },
  {
    name: 'Source',
    label: 'Source',
    type: 'select',
    default: 3,
    options: [{ value: 3, label: 'Close' }],
  },
];

describe('describeParams', () => {
  it('uses field order, field labels and option labels', () => {
    expect(describeParams({ Source: 3, Fast: 12 }, FIELDS)).toEqual([
      { label: 'Fast SMA', value: '12' },
      { label: 'Source', value: 'Close' },
    ]);
  });

  it('shows what it does not know as saved', () => {
    expect(describeParams({ Old: true, Source: 99 }, FIELDS)).toEqual([
      { label: 'Source', value: '99' },
      { label: 'Old', value: 'true' },
    ]);
  });
});
