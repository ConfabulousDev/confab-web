import type { Preview } from '@storybook/react-vite'
import { withThemeByDataAttribute } from '@storybook/addon-themes'
import { ThemeProvider } from '../src/contexts/ThemeContext'
import { setPricingTable } from '../src/utils/tokenStats'
import { PRICING_FIXTURE } from '../src/test/pricingFixture'
import { StoryQueryClient } from './StoryQueryClient'

// Import global styles so components render correctly
import '../src/styles/variables.css'
import '../src/index.css'
import '@fontsource/lobster/400.css'
import './preview.css'

// The frontend bundles no price data (CF-515); install a frozen table so
// cost-bearing stories render real numbers without a backend fetch.
setPricingTable(PRICING_FIXTURE)

const preview: Preview = {
  parameters: {
    controls: {
      matchers: {
       color: /(background|color)$/i,
       date: /Date$/i,
      },
    },
    backgrounds: { disable: true },
  },
  decorators: [
    withThemeByDataAttribute({
      themes: {
        light: 'light',
        dark: 'dark',
      },
      defaultTheme: 'light',
      attributeName: 'data-theme',
    }),
    (Story) => (
      <StoryQueryClient>
        <Story />
      </StoryQueryClient>
    ),
    // Wrapper to apply themed background and provide ThemeContext
    (Story) => (
      <ThemeProvider>
        <div style={{
          backgroundColor: 'var(--color-bg)',
          minHeight: '100vh',
          padding: '1rem'
        }}>
          <Story />
        </div>
      </ThemeProvider>
    ),
  ],
};

export default preview;