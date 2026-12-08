---
name: add-session-card
description: Add a new analytics card to the session summary panel. Covers backend analyzer, database migration, API response, and frontend component with Storybook stories.
---

# Add Session Analytics Card

Add a new analytics card to the session summary panel following the card-per-table architecture.

## Overview

The analytics system uses a **card-per-table** architecture where each card type has:
- Its own database table (`session_card_<name>`)
- Independent version constant for cache invalidation
- An **analyzer** (a `FileProcessor`) that extracts metrics from transcript files
- Frontend component registered in the card registry

## Instructions for Claude

Use **TodoWrite** to track all phases. This is a multi-step task requiring both backend and frontend changes.

### Phase 1: Plan the Card

Before writing any code:

- [ ] Understand what metrics the card will display
- [ ] Identify which transcript line types contain the data
- [ ] Plan the database schema (what columns are needed)
- [ ] Plan the API response format

### Phase 2: Backend - Database Migration

Create migration files in `backend/internal/db/migrations/`:

**Up migration** (`000XXX_session_card_<name>.up.sql`):
```sql
CREATE TABLE session_card_<name> (
    session_id UUID PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    version INT NOT NULL DEFAULT 1,
    computed_at TIMESTAMPTZ NOT NULL,
    up_to_line BIGINT NOT NULL,
    -- card-specific columns (use snake_case)
    my_metric BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX idx_session_card_<name>_version ON session_card_<name>(version);
```

**Down migration** (`000XXX_session_card_<name>.down.sql`):
```sql
DROP TABLE IF EXISTS session_card_<name>;
```

Get the next migration number:
```bash
ls backend/internal/db/migrations/*.up.sql | sort | tail -1
```

### Phase 3: Backend - Card Types

In `backend/internal/analytics/cards.go`, add:

1. **Version constant** (bump to invalidate all cached cards):
```go
const <Name>CardVersion = 1
```

2. **Data type** (the card's API wire shape; also the record's payload and embedded in `ComputeResult`, so its field names must not collide with another card's):
```go
type <Name>CardData struct {
    MyMetric int64 `json:"my_metric"`
}
```

3. **Record type** (shared `CardHeader` + Data; store Data in one `data JSONB` column):
```go
type <Name>CardRecord struct {
    CardHeader
    Data <Name>CardData `json:"data"`
}

func (c *<Name>CardRecord) header() *CardHeader {
    if c == nil {
        return nil
    }
    return &c.CardHeader
}

// IsValid reports whether the <Name> card is current (see CardHeader.isValid).
func (c *<Name>CardRecord) IsValid(currentLineCount int64) bool {
    return c.header().isValid(<Name>CardVersion, currentLineCount)
}
```

4. **Add to Cards struct, AllValid() and ServableStale()**

### Phase 4: Backend - Analyzer

Create `backend/internal/analytics/analyzer_<name>.go`:

```go
package analytics

// <Name>Result contains <name> metrics.
type <Name>Result struct {
    MyMetric int64
}

// <Name>Analyzer extracts <name> metrics from transcripts. It implements
// FileProcessor: computeStreaming calls ProcessFile once for the main file,
// then once per streamed agent file, then Finalize.
type <Name>Analyzer struct {
    result <Name>Result
}

// ProcessFile accumulates metrics from one file (main first, then agents).
func (a *<Name>Analyzer) ProcessFile(file *TranscriptFile, isMain bool) {
    if !isMain {
        return // main-only analyzers stop here
    }
    for _, line := range file.Lines {
        // Use line helpers to extract data
        if line.IsAssistantMessage() {
            // Process assistant messages
        }
        if line.IsUserMessage() {
            // Process user messages
        }
    }
}

// Finalize runs after every file; hasAgentFile reports which agent ids had a file.
func (a *<Name>Analyzer) Finalize(hasAgentFile func(string) bool) {}

// Result returns the accumulated metrics.
func (a *<Name>Analyzer) Result() *<Name>Result {
    return &a.result
}
```

**TranscriptFile fields/methods:**
- `file.Lines` - parsed lines
- `file.AgentID` - empty for the main transcript
- `file.AssistantMessageGroups()` - assistant lines deduplicated by `message.id` (use for token/response counts)

**TranscriptLine helpers:**
- `IsUserMessage()` - true for user messages
- `IsAssistantMessage()` - true for assistant messages with usage
- `IsHumanMessage()` - true for human prompts (not tool results)
- `IsToolResultMessage()` - true for tool result messages
- `IsCompactBoundary()` - true for compaction markers
- `GetTimestamp()` - parse timestamp
- `GetToolUses()` - extract tool_use blocks
- `GetContentBlocks()` - get all content blocks
- `GetAgentResults()` - get subagent/Task results
- `GetModel()` - get model ID
- `HasTextContent()` - true if message has text
- `HasThinking()` - true if message has thinking block

### Phase 5: Backend - Wire Up

1. **Add to ComputeResult** in `compute_result.go`:
```go
// In ComputeResult struct (embedded; fields are promoted)
<Name>CardData
```

2. **Register analyzer** in `computeStreaming()` (`claude_compute.go`) — instantiate it and add it to the `processors` slice:
```go
<name>Analyzer := &<Name>Analyzer{}
processors := []FileProcessor{
    // ... existing analyzers ...
    <name>Analyzer,
}
```

3. **Populate result** in `computeStreaming()`:
```go
return &ComputeResult{
    // ... existing fields ...
    <Name>CardData: *<name>Analyzer.Result(), // Result() returns *<Name>CardData
}
```

4. **Store operations** in `store.go`:
   - Add `get<Name>Card()` method
   - Add `upsert<Name>Card()` method
   - Update `GetCards()` to include new card
   - Update `UpsertCards()` to include new card

5. **Card creation** in `store.go` `ToCards()`:
```go
<Name>: &<Name>CardRecord{header(<Name>CardVersion), r.<Name>CardData},
```

6. **API response** in `store.go` `ToResponse()`:
```go
if c.<Name> != nil {
    response.Cards["<name>"] = c.<Name>.Data // a value, not a pointer
}
```

### Phase 6: Backend - Tests

Run backend tests (Docker must be running; set `DOCKER_HOST` if your socket isn't the default, e.g. `unix://$HOME/.orbstack/run/docker.sock`):
```bash
cd backend && go test ./...
```

### Phase 7: Frontend - Zod Schema

In `frontend/src/schemas/api.ts`:

1. Add card data schema:
```typescript
export const <Name>CardDataSchema = z.object({
  my_metric: z.number(),
});
```

2. Add to `AnalyticsCardsSchema`:
```typescript
<name>: <Name>CardDataSchema.optional(),
```

3. Export type:
```typescript
export type <Name>CardData = z.infer<typeof <Name>CardDataSchema>;
```

### Phase 8: Frontend - Card Component

Create `frontend/src/components/session/cards/<Name>Card.tsx`:

```typescript
import { CardWrapper, StatRow, CardLoading } from './Card';
import type { <Name>CardData } from '@/schemas/api';
import type { CardProps } from './types';

const TOOLTIPS = {
  myMetric: 'Description of what this metric means',
};

export function <Name>Card({ data, loading }: CardProps<<Name>CardData>) {
  if (loading && !data) {
    return (
      <CardWrapper title="<Display Name>">
        <CardLoading />
      </CardWrapper>
    );
  }

  if (!data) return null;

  return (
    <CardWrapper title="<Display Name>">
      <StatRow
        label="My Metric"
        value={data.my_metric}
        tooltip={TOOLTIPS.myMetric}
      />
    </CardWrapper>
  );
}
```

### Phase 9: Frontend - Register Card

1. In `registry.ts`:
   - Import the card component
   - Add to `cardRegistry` array with appropriate order

2. In `index.ts`:
   - Export the card component

3. Update `registry.test.ts`:
   - Add new card to expected cards list

### Phase 10: Frontend - Storybook

Create `frontend/src/components/session/cards/<Name>Card.stories.tsx`:

```typescript
import type { Meta, StoryObj } from '@storybook/react-vite';
import { <Name>Card } from './<Name>Card';

const meta: Meta<typeof <Name>Card> = {
  title: 'Session/Cards/<Name>Card',
  component: <Name>Card,
  parameters: { layout: 'centered' },
  decorators: [
    (Story) => (
      <div style={{ width: '280px' }}>
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof <Name>Card>;

export const Default: Story = {
  args: {
    data: { my_metric: 42 },
    loading: false,
  },
};

export const Loading: Story = {
  args: {
    data: undefined,
    loading: true,
  },
};
```

### Phase 11: Frontend - Tests & Build

```bash
cd frontend && npm run build && npm run lint && npm test
cd frontend && npm run build-storybook
```

### Phase 12: Documentation

Update `backend/API.md` with the new card schema in the analytics response.

## Common Patterns

### Time-based invalidation

For cards that should refresh periodically:
```go
func (c *<Name>CardRecord) IsValid(currentLineCount int64) bool {
    if c == nil || c.Version != <Name>CardVersion {
        return false
    } // Version and ComputedAt are promoted from CardHeader
    return time.Since(c.ComputedAt) < time.Hour
}
```

### Conditional rendering and grid layout

The registry's `shouldRender(data, ctx)` is the **only** visibility gate (wtg6). Omitted, it defaults to `data != null`. Cards that shouldn't show when their data is empty declare it:

```typescript
{
  key: 'my_card',
  title: 'My Card',
  component: MyCard,
  order: 5,
  span: 2,
  shouldRender: (data: MyCardData | null) => !!data && data.total_count > 0,
}
```

The panel applies the gate even while a poll refetches (`loading` is true on every poll), so a hidden card never flashes a skeleton or leaves an empty grid cell. Don't add an in-component `if (data.total_count === 0) return null` — keep only `if (!data) return null` for type narrowing. There is no CSS `:empty` fallback.

Every card receives `provider` (`CardProps.provider`); read provider-specific copy from `getAdapter(provider)`, never a provider-id literal. A card that needs panel state or another card's data gets it from `getExtraProps(ctx)` on its registry entry — `SessionSummaryPanel` stays untouched.

### Processing agent files

For metrics that include subagent data:
```go
// Process all files - main and agents
for _, file := range fc.AllFiles() {
    for _, line := range file.Lines {
        // Process each line
    }
}
```

### Building tool ID maps

For correlating tool_use with tool_result:
```go
toolIDToName := file.BuildToolUseIDToNameMap()
```

## Checklist Before Commit

- [ ] Migration creates and drops table correctly
- [ ] Version constant is defined
- [ ] Analyzer extracts correct metrics
- [ ] Store operations handle get/upsert
- [ ] API response includes new card
- [ ] Zod schema validates card data
- [ ] Frontend component renders correctly
- [ ] Card is registered in registry
- [ ] If the card should hide when its data is empty, `shouldRender` is defined in the registry (no in-card empty check)
- [ ] Storybook stories cover key states
- [ ] All backend tests pass
- [ ] All frontend tests pass
- [ ] API.md is updated
