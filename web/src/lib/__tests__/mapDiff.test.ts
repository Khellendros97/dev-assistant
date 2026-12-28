import { describe, expect, it } from 'vitest';
import { buildInitialBaselineDiffView, findPreviousMinor } from '../mapDiff';
import { decideMetaSync } from '../sync';
import type { TreeData } from '../../types';

describe('findPreviousMinor（minor 从 0 开始的版本序列）', () => {
  it('首个版本（含 minor=0 与非 0 起点）没有上一版本时返回 null，而非 0', () => {
    expect(findPreviousMinor([2, 1, 0], 0)).toBeNull();
    expect(findPreviousMinor([0], 0)).toBeNull();
    expect(findPreviousMinor([3, 2], 2)).toBeNull();
  });

  it('后续版本返回真实上一版本 minor', () => {
    expect(findPreviousMinor([2, 1, 0], 2)).toBe(1);
    expect(findPreviousMinor([2, 1, 0], 1)).toBe(0);
  });
});

describe('buildInitialBaselineDiffView（初始基准全部新增）', () => {
  it('将所有非根节点标记为新增并统计待澄清问题', () => {
    const tree: TreeData = {
      root: {
        id: 'root',
        type: 'topic',
        text: '需求根',
        children: [
          {
            id: 'q1',
            type: 'question',
            text: '登录方式？',
            children: [{ id: 'sub', type: 'note', text: '补充说明', children: [] }],
          },
          { id: 'q2', type: 'question', text: '部署环境？', answer: 'Linux', children: [] },
        ],
      },
    };
    const view = buildInitialBaselineDiffView(tree, 'draft', '当前草稿');
    expect(view.from).toBeLessThan(0);
    expect(view.data.summary.added).toBe(3);
    expect(view.data.summary.new_questions).toBe(2);
    expect(view.data.summary.open_questions).toBe(1);
    expect(view.metaById.get('q1')?.status).toBe('added');
    expect(view.metaById.get('sub')?.status).toBe('added');
    expect(view.metaById.get('root')).toBeUndefined();
  });
});

describe('decideMetaSync（null 与 minor=0 的新发布检测）', () => {
  it('本地从未发布（latest_minor=null）而服务端发布了 vX.0（minor=0）时识别为新版本', () => {
    const d = decideMetaSync({
      localBaseRev: 1,
      serverDraftRev: 1,
      dirty: false,
      saveState: 'saved',
      localLatestMinor: null,
      serverLatestMinor: 0,
    });
    expect(d.newPublishedVersion).toBe(true);
  });
});
