import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/react';
import MultiSelectFilter, { type MultiSelectFilterProps } from './MultiSelectFilter';
import { UserIcon } from '@/components/icons';

function props(overrides: Partial<MultiSelectFilterProps> = {}): MultiSelectFilterProps {
  return {
    icon: UserIcon,
    label: 'Owner',
    pluralNoun: 'owners',
    options: ['alice@co.com', 'bob@co.com', 'carol@co.com'],
    selected: [],
    onChange: vi.fn(),
    ...overrides,
  };
}

function trigger() {
  return screen.getByRole('button', { name: 'Owner Filter' });
}

describe('MultiSelectFilter button', () => {
  it('names the button "<label> Filter" via aria-label and title', () => {
    render(<MultiSelectFilter {...props()} />);
    expect(trigger()).toHaveAttribute('title', 'Owner Filter');
  });

  it('reads "All <label>s" when nothing is selected', () => {
    render(<MultiSelectFilter {...props()} />);
    expect(trigger()).toHaveTextContent('All Owners');
  });

  it('reads the raw option when exactly one is selected and labelFor is absent', () => {
    render(<MultiSelectFilter {...props({ selected: ['bob@co.com'] })} />);
    expect(trigger()).toHaveTextContent('bob@co.com');
  });

  it('reads labelFor(option) when exactly one is selected', () => {
    render(<MultiSelectFilter {...props({ selected: ['bob@co.com'], labelFor: (o) => o.toUpperCase() })} />);
    expect(trigger()).toHaveTextContent('BOB@CO.COM');
  });

  it('reads "N <pluralNoun>" when more than one is selected', () => {
    render(<MultiSelectFilter {...props({ selected: ['alice@co.com', 'bob@co.com'] })} />);
    expect(trigger()).toHaveTextContent('2 owners');
  });

  it('still counts a selected value that is no longer among the options', () => {
    render(<MultiSelectFilter {...props({ selected: ['alice@co.com', 'gone@co.com'] })} />);
    expect(trigger()).toHaveTextContent('2 owners');
  });

  it('is highlighted only when something is selected', () => {
    const { unmount } = render(<MultiSelectFilter {...props()} />);
    expect(trigger().className).not.toMatch(/active/);
    unmount();
    render(<MultiSelectFilter {...props({ selected: ['alice@co.com'] })} />);
    expect(trigger().className).toMatch(/active/);
  });
});

describe('MultiSelectFilter dropdown', () => {
  it('is closed until the button is clicked, then shows a checkbox per option in order', () => {
    render(<MultiSelectFilter {...props()} />);
    expect(screen.queryAllByRole('checkbox')).toHaveLength(0);
    fireEvent.click(trigger());
    expect(screen.getAllByRole('checkbox').map((c) => c.closest('label')?.textContent)).toEqual([
      'alice@co.com',
      'bob@co.com',
      'carol@co.com',
    ]);
  });

  it('checks the selected options only', () => {
    render(<MultiSelectFilter {...props({ selected: ['bob@co.com'] })} />);
    fireEvent.click(trigger());
    expect(screen.getByRole('checkbox', { name: 'bob@co.com' })).toBeChecked();
    expect(screen.getByRole('checkbox', { name: 'alice@co.com' })).not.toBeChecked();
  });

  it('checking an unselected option emits it appended to the selection', () => {
    const onChange = vi.fn();
    render(<MultiSelectFilter {...props({ selected: ['bob@co.com'], onChange })} />);
    fireEvent.click(trigger());
    fireEvent.click(screen.getByRole('checkbox', { name: 'alice@co.com' }));
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith(['bob@co.com', 'alice@co.com']);
  });

  it('unchecking the last selected option emits []', () => {
    const onChange = vi.fn();
    render(<MultiSelectFilter {...props({ selected: ['bob@co.com'], onChange })} />);
    fireEvent.click(trigger());
    fireEvent.click(screen.getByRole('checkbox', { name: 'bob@co.com' }));
    expect(onChange).toHaveBeenCalledWith([]);
  });

  it('renders labelFor text and an iconFor icon in each row', () => {
    render(
      <MultiSelectFilter
        {...props({
          labelFor: (o) => `name:${o}`,
          iconFor: (o) => <svg data-testid={`icon-${o}`} />,
        })}
      />,
    );
    fireEvent.click(trigger());
    expect(screen.getByRole('checkbox', { name: 'name:alice@co.com' })).toBeInTheDocument();
    expect(screen.getByTestId('icon-alice@co.com')).toBeInTheDocument();
  });

  it('renders no icon column when iconFor is absent', () => {
    render(<MultiSelectFilter {...props()} />);
    fireEvent.click(trigger());
    expect(screen.getByText('alice@co.com').closest('label')?.querySelector('svg')).toBeNull();
  });

  it('ellipsizes row text only when truncate is set', () => {
    const { unmount } = render(<MultiSelectFilter {...props({ truncate: true })} />);
    fireEvent.click(trigger());
    expect(screen.getByText('alice@co.com').className).toMatch(/repoName/);
    unmount();

    render(<MultiSelectFilter {...props()} />);
    fireEvent.click(trigger());
    expect(screen.getByText('alice@co.com').className).not.toMatch(/repoName/);
  });
});
