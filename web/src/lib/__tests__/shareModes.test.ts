import { describe, expect, it } from 'vitest';
import {
  isReadwriteMode,
  normalizeShareMode,
  shareModeLabel,
  shareProjectEntries,
  shareScopeLabel,
} from '../shareModes';
import type { ShareOverview } from '../../types';

describe('shareModes helpers', () => {
  it('defaults empty or unknown mode to qa', () => {
    expect(normalizeShareMode(undefined)).toBe('qa');
    expect(normalizeShareMode('')).toBe('qa');
    expect(normalizeShareMode('readonly')).toBe('readonly');
    expect(normalizeShareMode('readwrite')).toBe('readwrite');
    expect(shareModeLabel('')).toBe('问答模式');
    expect(shareModeLabel('readwrite')).toBe('读写模式');
  });

  it('labels project vs collection scope', () => {
    expect(shareScopeLabel('project')).toBe('项目');
    expect(shareScopeLabel('collection')).toBe('项目集');
  });

  it('normalizes project entries from projects[] or legacy top-level fields', () => {
    const single: ShareOverview = {
      scope: 'project',
      mode: 'readonly',
      project: { id: 'p1', name: '项目一', description: '' },
      maps: [{ id: 'm1', major: 1, title: '导图一', latest_version: 'v1.0', draft_rev: 2, question_count: 1, open_questions: 1 }],
      expires_at: '2027-01-08T00:00:00Z',
    };
    expect(shareProjectEntries(single)).toHaveLength(1);
    expect(shareProjectEntries(single)[0].maps[0].id).toBe('m1');
    expect(shareProjectEntries(single)[0].artifacts).toEqual([]);

    const coll: ShareOverview = {
      scope: 'collection',
      mode: 'readwrite',
      can_write: true,
      collection: { id: 'c1', name: '集合', description: '' },
      projects: [
        { project: { id: 'p2', name: '项目二', description: '' }, maps: [], artifacts: [] },
      ],
      expires_at: '2027-01-08T00:00:00Z',
    };
    expect(shareProjectEntries(coll)).toHaveLength(1);
    expect(shareProjectEntries(coll)[0].project.id).toBe('p2');
    expect(isReadwriteMode(coll)).toBe(true);
    expect(isReadwriteMode({ ...coll, can_write: false })).toBe(false);
  });
});
