import { hierarchy, tree } from 'd3-hierarchy';
import type { MindNode } from '../types';
import { countDescendants } from './tree';

export const NODE_WIDTH = 256;
export const NODE_HEIGHT = 104;
export const DEFAULT_VERTICAL_GAP = 128;
export const DEFAULT_HORIZONTAL_GAP = 308;

export interface LayoutOptions {
  collapsed?: Iterable<string> | Record<string, boolean>;
  verticalGap?: number;
  horizontalGap?: number;
}

export interface LayoutItem {
  id: string;
  node: MindNode;
  parentId: string | null;
  x: number;
  y: number;
  depth: number;
  hasChildren: boolean;
  collapsed: boolean;
  hiddenCount: number;
}

export interface LayoutResult {
  items: LayoutItem[];
  positions: Map<string, { x: number; y: number }>;
  edges: Array<{ id: string; source: string; target: string }>;
  bounds: { minX: number; maxX: number; minY: number; maxY: number; width: number; height: number };
}

interface HNodeData {
  id: string;
  node: MindNode;
  parentId: string | null;
  collapsed: boolean;
  hiddenCount: number;
  children: HNodeData[];
}

function toCollapsedSet(collapsed?: Iterable<string> | Record<string, boolean>): Set<string> {
  if (!collapsed) return new Set();
  if (Array.isArray(collapsed)) return new Set(collapsed);
  if (typeof (collapsed as Set<string>)[Symbol.iterator] === 'function') {
    return new Set(collapsed as Iterable<string>);
  }
  const set = new Set<string>();
  for (const [k, v] of Object.entries(collapsed as Record<string, boolean>)) {
    if (v) set.add(k);
  }
  return set;
}

function buildHierarchyData(node: MindNode, parentId: string | null, collapsedSet: Set<string>): HNodeData {
  const isCollapsed = collapsedSet.has(node.id) && (node.children || []).length > 0;
  const kids = isCollapsed ? [] : (node.children || []);
  return {
    id: node.id,
    node,
    parentId,
    collapsed: isCollapsed,
    hiddenCount: isCollapsed ? countDescendants(node) : 0,
    children: kids.map((k) => buildHierarchyData(k, node.id, collapsedSet)),
  };
}

/**
 * 横向树布局：根在左（x=0），子节点向右（x 随深度递增）。
 * 使用 d3.tree().nodeSize([verticalGap, horizontalGap])，其中 d3 的 d.x 对应屏幕纵向 y，d.y 对应屏幕横向 x。
 */
export function computeTreeLayout(root: MindNode, options: LayoutOptions = {}): LayoutResult {
  const collapsedSet = toCollapsedSet(options.collapsed);
  const verticalGap = options.verticalGap ?? DEFAULT_VERTICAL_GAP;
  const horizontalGap = options.horizontalGap ?? DEFAULT_HORIZONTAL_GAP;

  const data = buildHierarchyData(root, null, collapsedSet);
  const hier = hierarchy<HNodeData>(data, (d) => d.children);
  const layout = tree<HNodeData>().nodeSize([verticalGap, horizontalGap]);
  layout(hier);

  const rootBreadth = hier.x ?? 0;
  const positions = new Map<string, { x: number; y: number }>();
  const items: LayoutItem[] = [];
  const edges: Array<{ id: string; source: string; target: string }> = [];

  let minX = Infinity;
  let maxX = -Infinity;
  let minY = Infinity;
  let maxY = -Infinity;

  hier.each((d) => {
    const x = (d.y ?? 0);
    const y = (d.x ?? 0) - rootBreadth;
    positions.set(d.data.id, { x, y });
    items.push({
      id: d.data.id,
      node: d.data.node,
      parentId: d.data.parentId,
      x,
      y,
      depth: d.depth,
      hasChildren: (d.data.node.children || []).length > 0,
      collapsed: d.data.collapsed,
      hiddenCount: d.data.hiddenCount,
    });
    if (d.data.parentId) {
      edges.push({
        id: `e-${d.data.parentId}-${d.data.id}`,
        source: d.data.parentId,
        target: d.data.id,
      });
    }
    minX = Math.min(minX, x);
    maxX = Math.max(maxX, x + NODE_WIDTH);
    minY = Math.min(minY, y);
    maxY = Math.max(maxY, y + NODE_HEIGHT);
  });

  if (!items.length) {
    return {
      items: [],
      positions,
      edges,
      bounds: { minX: 0, maxX: NODE_WIDTH, minY: 0, maxY: NODE_HEIGHT, width: NODE_WIDTH, height: NODE_HEIGHT },
    };
  }

  return {
    items,
    positions,
    edges,
    bounds: {
      minX,
      maxX,
      minY,
      maxY,
      width: maxX - minX,
      height: maxY - minY,
    },
  };
}
