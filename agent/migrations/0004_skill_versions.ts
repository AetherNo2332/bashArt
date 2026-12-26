// Freezes the send-time skill version pins alongside the frozen skill ids.
//
// `skill_versions_json` is a JSON object mapping skillId -> immutable
// versionId captured from the platform profile when the message was sent and
// copied verbatim to the run. Execution/recovery reads only this persisted
// value: it never falls back to the profile's current skill versions. An empty
// value (`{}`) is an old/unpinned row; skill.file.read then fails closed with
// a deterministic tool error.
import type { Migration, MigrationColumn } from './index.js';

const MESSAGE_COLUMNS: MigrationColumn[] = [
  {
    table: 'agent_messages',
    column: 'skill_versions_json',
    sqlite: "skill_versions_json TEXT NOT NULL DEFAULT '{}'",
    postgres: "skill_versions_json TEXT NOT NULL DEFAULT '{}'",
  },
];

const RUN_COLUMNS: MigrationColumn[] = [
  {
    table: 'agent_runs',
    column: 'skill_versions_json',
    sqlite: "skill_versions_json TEXT NOT NULL DEFAULT '{}'",
    postgres: "skill_versions_json TEXT NOT NULL DEFAULT '{}'",
  },
];

export const skillVersionsMigration: Migration = {
  version: '0004',
  name: 'frozen_skill_versions',
  addColumns: {
    sqlite: [...MESSAGE_COLUMNS, ...RUN_COLUMNS],
    postgres: [...MESSAGE_COLUMNS, ...RUN_COLUMNS],
  },
  statements: { sqlite: [], postgres: [] },
};
