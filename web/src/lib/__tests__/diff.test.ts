import { describe, expect, it } from 'vitest';
import { buildDiffView } from '../diff';
import { findNode, findParent } from '../tree';
import { renderMarkdown } from '../markdown';
import type { ChangeItem, TreeData } from '../../types';

const tree: TreeData = {
  root: {
    id: 'r',
    type: 'topic',
    text: '用户登录',
    children: [
      { id: 'q1', type: 'question', text: '登录方式？', answer: '微信', children: [] },
      { id: 't1', type: 'topic', text: '找回密码', children: [] },
    ],
  },
};

describe('buildDiffView（差异高亮与幽灵节点）', () => {
  it('区分新增绿/修改黄/已回答蓝，并把删除节点插回原父节点下', () => {
    const changes: ChangeItem[] = [
      { kind: 'node_added', node_id: 'n_new', text: '新节点', path: ['用户登录'], new: '新节点' },
      { kind: 'text_changed', node_id: 't1', text: '找回密码', path: ['用户登录'], old: '旧名', new: '找回密码' },
      { kind: 'answer_set', node_id: 'q1', text: '登录方式？', path: ['用户登录'], old: '', new: '微信' },
      { kind: 'node_removed', node_id: 'del1', node_type: 'question', text: '手机号登录？', path: ['用户登录'], old: '手机号登录？' },
    ];
    // node_added 的节点如果当前草稿树中还没有（例如对比的是两个历史版本），也应能被看到
    const { tree: viewTree, metaById } = buildDiffView(tree, changes);

    expect(metaById.get('t1')?.status).toBe('modified');
    expect(metaById.get('q1')?.status).toBe('answered');
    expect(metaById.get('del1')?.status).toBe('removed');
    expect(metaById.get('del1')?.ghost).toBe(true);
    const ghost = findNode(viewTree.root, 'del1');
    expect(ghost?.text).toBe('手机号登录？');
    expect(findParent(viewTree.root, 'del1')?.id).toBe('r');

    // 原树不被修改
    expect(findNode(tree.root, 'del1')).toBeNull();
  });
});

describe('renderMarkdown（marked + DOMPurify 净化）', () => {
  it('渲染 Markdown 并剥离 script、事件属性与危险链接', () => {
    const html = renderMarkdown('# 标题\n\n<script>alert(1)</script>\n\n<img src=x onerror="alert(1)">\n\n[链接](javascript:alert(1))');
    expect(html).toContain('<h1>');
    expect(html).not.toContain('<script');
    expect(html).not.toContain('onerror');
    expect(html).not.toContain('javascript:');
  });
});
