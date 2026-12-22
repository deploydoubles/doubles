import { mkdirSync, symlinkSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { resolveCommit } from '../src/commit.js';
import { tempRoot } from './helpers.js';

const A = 'a'.repeat(40);
const B = 'b'.repeat(40);
const C = 'c'.repeat(40);
const D = 'd'.repeat(40);
const none = () => null;

describe('resolveCommit', () => {
  it('prefers platform variables, in order', () => {
    const root = tempRoot();
    writeFileSync(join(root, 'REVISION'), B);
    expect(resolveCommit(root, (name) => ({ RENDER_GIT_COMMIT: A, DEPLOY_COMMIT: C })[name] ?? null)).toBe(A);
    expect(resolveCommit(root, (name) => ({ SOURCE_VERSION: C.toUpperCase() })[name] ?? null)).toBe(C);
  });

  it('falls back to the REVISION file, then .git read as files', () => {
    const root = tempRoot();
    mkdirSync(join(root, '.git/refs/heads'), { recursive: true });
    writeFileSync(join(root, '.git/HEAD'), 'ref: refs/heads/main\n');
    writeFileSync(join(root, '.git/packed-refs'), `# pack-refs with: peeled\n${D} refs/heads/main\n`);
    expect(resolveCommit(root, none)).toBe(D);

    writeFileSync(join(root, '.git/refs/heads/main'), `${C}\n`);
    expect(resolveCommit(root, none)).toBe(C);

    writeFileSync(join(root, 'REVISION'), `${B}\n`);
    expect(resolveCommit(root, none)).toBe(B);
  });

  it('reads a detached HEAD and ignores what is not a sha', () => {
    const root = tempRoot();
    mkdirSync(join(root, '.git'));
    writeFileSync(join(root, '.git/HEAD'), A);
    expect(resolveCommit(root, (name) => (name === 'DEPLOY_COMMIT' ? 'not-a-sha' : null))).toBe(A);
    expect(resolveCommit(tempRoot(), none)).toBeNull();
  });

  it('uses the nearest .git above an app in a subfolder', () => {
    const repo = tempRoot();
    const app = join(repo, 'apps/web');
    mkdirSync(join(repo, '.git/refs/heads'), { recursive: true });
    mkdirSync(app, { recursive: true });
    writeFileSync(join(repo, '.git/HEAD'), 'ref: refs/heads/main\n');
    writeFileSync(join(repo, '.git/refs/heads/main'), `${A}\n`);
    expect(resolveCommit(app, none)).toBe(A);

    mkdirSync(join(repo, 'apps/.git'));
    writeFileSync(join(repo, 'apps/.git/HEAD'), B);
    expect(resolveCommit(app, none)).toBe(B);

    writeFileSync(join(app, 'REVISION'), C);
    expect(resolveCommit(app, none)).toBe(C);
  });

  it('reads a relative .git file from the folder that has it', () => {
    const repo = tempRoot();
    mkdirSync(join(repo, 'real'));
    mkdirSync(join(repo, 'web'));
    writeFileSync(join(repo, 'real/HEAD'), D);
    writeFileSync(join(repo, '.git'), 'gitdir: real\n');
    expect(resolveCommit(join(repo, 'web'), none)).toBe(D);
  });

  it('looks past an empty .git folder', () => {
    const repo = tempRoot();
    mkdirSync(join(repo, '.git'));
    mkdirSync(join(repo, 'web/.git'), { recursive: true });
    writeFileSync(join(repo, '.git/HEAD'), A);
    expect(resolveCommit(join(repo, 'web'), none)).toBe(A);
  });

  it('looks above the target of a symlink, not above the symlink', () => {
    const release = tempRoot();
    const elsewhere = tempRoot();
    mkdirSync(join(release, '.git'));
    mkdirSync(join(release, 'web'));
    writeFileSync(join(release, '.git/HEAD'), A);
    symlinkSync(join(release, 'web'), join(elsewhere, 'current'));
    expect(resolveCommit(join(elsewhere, 'current'), none)).toBe(A);
  });
});
