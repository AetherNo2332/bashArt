// Adds the frozen reasoning level chosen for a queued message.
//
// The message row is the frozen per-run input: the snapshot builder resolves
// the canonical Pi level from this column plus the model's published reasoning
// capability and writes it into Snapshot.reasoning_level. An empty value is a
// legacy / unset row and resolves to the model default (or "off").
import type { Migration, MigrationColumn } from './index.js';

const MESSAGE_COLUMNS: MigrationColumn[] = [
  {
    table: 'agent_messages',
    column: 'reasoning_level',
    sqlite: "reasoning_level TEXT NOT NULL DEFAULT ''",
    postgres: "reasoning_level TEXT NOT NULL DEFAULT ''",
  },
];

export const reasoningLevelMigration: Migration = {
  version: '0003',
  name: 'message_reasoning_level',
  addColumns: { sqlite: MESSAGE_COLUMNS, postgres: MESSAGE_COLUMNS },
  statements: { sqlite: [], postgres: [] },
};
