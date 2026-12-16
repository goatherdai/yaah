export interface FileTreeNode {
  name: string;
  path: string;
  isDir: boolean;
  children: FileTreeNode[];
}

function sortNodes(nodes: FileTreeNode[]): void {
  nodes.sort((a, b) => {
    if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
    return a.name.localeCompare(b.name);
  });
  for (const node of nodes) {
    if (node.isDir) sortNodes(node.children);
  }
}

// Build a directory tree from workspace-relative file paths.
export function buildFileTree(files: string[]): FileTreeNode[] {
  const root: FileTreeNode = { name: "", path: "", isDir: true, children: [] };
  for (const file of files) {
    const parts = file.split("/").filter(Boolean);
    if (parts.length === 0) continue;
    let parent = root;
    let prefix = "";
    for (let i = 0; i < parts.length - 1; i++) {
      prefix = prefix ? `${prefix}/${parts[i]}` : parts[i];
      let child = parent.children.find((c) => c.isDir && c.name === parts[i]);
      if (!child) {
        child = { name: parts[i], path: prefix, isDir: true, children: [] };
        parent.children.push(child);
      }
      parent = child;
    }
    const name = parts[parts.length - 1];
    if (!parent.children.some((c) => !c.isDir && c.name === name)) {
      parent.children.push({ name, path: file, isDir: false, children: [] });
    }
  }
  sortNodes(root.children);
  return root.children;
}

export function filterFileTree(nodes: FileTreeNode[], query: string): FileTreeNode[] {
  const q = query.trim().toLowerCase();
  if (!q) return nodes;
  const visit = (node: FileTreeNode): FileTreeNode | null => {
    if (!node.isDir) {
      return node.path.toLowerCase().includes(q) || node.name.toLowerCase().includes(q) ? node : null;
    }
    const children = node.children
      .map(visit)
      .filter((child): child is FileTreeNode => child !== null);
    if (children.length === 0 && !node.path.toLowerCase().includes(q)) return null;
    return { ...node, children };
  };
  return nodes.map(visit).filter((node): node is FileTreeNode => node !== null);
}

export interface FlatTreeRow {
  node: FileTreeNode;
  depth: number;
}

// Flatten a tree into rows for rendering, hiding children of collapsed dirs.
export function flattenFileTree(nodes: FileTreeNode[], collapsed: Set<string>): FlatTreeRow[] {
  const rows: FlatTreeRow[] = [];
  const walk = (list: FileTreeNode[], depth: number) => {
    for (const node of list) {
      rows.push({ node, depth });
      if (node.isDir && !collapsed.has(node.path)) {
        walk(node.children, depth + 1);
      }
    }
  };
  walk(nodes, 0);
  return rows;
}
