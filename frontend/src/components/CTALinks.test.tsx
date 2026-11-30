import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import CTALinks from './CTALinks';

describe('CTALinks', () => {
  it('renders Docs and GitHub links in that order', () => {
    render(<CTALinks />);
    const links = screen.getAllByRole('link');
    expect(links).toHaveLength(2);
    expect(links[0]).toHaveTextContent(/^Docs/);
    expect(links[1]).toHaveTextContent(/^GitHub/);
  });

  it('points Docs at the Introduction page on code-docs.confabulous.dev', () => {
    render(<CTALinks />);
    expect(screen.getByRole('link', { name: /^Docs/ })).toHaveAttribute(
      'href',
      'https://code-docs.confabulous.dev/getting-started/introduction/',
    );
  });

  it('points GitHub at the confab-web repo', () => {
    render(<CTALinks />);
    expect(screen.getByRole('link', { name: /^GitHub/ })).toHaveAttribute(
      'href',
      'https://github.com/ConfabulousDev/confab-web',
    );
  });

  it('opens every link in a new tab with safe rel attributes', () => {
    render(<CTALinks />);
    for (const link of screen.getAllByRole('link')) {
      expect(link).toHaveAttribute('target', '_blank');
      expect(link).toHaveAttribute('rel', 'noopener noreferrer');
    }
  });
});
