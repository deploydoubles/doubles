import { execFileSync, spawnSync } from 'node:child_process';
import { cpSync, mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

const root = new URL('../../', import.meta.url).pathname;

describe('catalog generation', () => {
  it('keeps single-app entries unchanged and expands repository apps in manifest order', () => {
    const catalog = JSON.parse(readFileSync(join(root, 'catalog.json'), 'utf8'));
    for (const id of ['php-mysql', 'nextjs-postgres', 'laravel-mysql-redis-worker', 'symfony-postgres-worker']) {
      const { $schema, ...manifest } = JSON.parse(readFileSync(join(root, 'doubles', id, 'double.json'), 'utf8'));
      expect(catalog.doubles.find((entry: { id: string }) => entry.id === id)).toEqual({
        ...manifest, repository: `https://github.com/deploydoubles/${id}`, broken: expect.any(Boolean),
      });
    }
    const entry = catalog.doubles.find((entry: { id: string }) => entry.id === 'monorepo-php-node');
    expect(entry.apps.map((app: { directory: string }) => app.directory)).toEqual(['api', 'web']);
    for (const app of entry.apps) {
      const { $schema, ...manifest } = JSON.parse(readFileSync(join(root, 'doubles/monorepo-php-node', app.directory, 'double.json'), 'utf8'));
      expect(app).toEqual({ ...manifest, directory: app.directory });
    }
  });

  it('checks generated output, preserves broken flags and accepts only repository ids for --broken', () => {
    const fixture = mkdtempSync(join(tmpdir(), 'dd-catalog-'));
    try {
      mkdirSync(join(fixture, 'scripts'));
      cpSync(join(root, 'scripts/build-catalog'), join(fixture, 'scripts/build-catalog'));
      // Copy manifests only: local app installs must not make this fixture expensive.
      for (const relative of ['php-mysql/double.json', 'monorepo-php-node/doubles.json', 'monorepo-php-node/api/double.json', 'monorepo-php-node/web/double.json']) {
        const target = join(fixture, 'doubles', relative);
        mkdirSync(join(target, '..'), { recursive: true });
        cpSync(join(root, 'doubles', relative), target);
      }
      const script = join(fixture, 'scripts/build-catalog');
      const run = (...args: string[]) => execFileSync(process.execPath, [script, ...args], { encoding: 'utf8' });
      run('--broken', 'monorepo-php-node');
      run();
      expect(JSON.parse(readFileSync(join(fixture, 'catalog.json'), 'utf8')).doubles.filter((entry: { broken: boolean }) => entry.broken).map((entry: { id: string }) => entry.id)).toEqual(['monorepo-php-node']);
      expect(run('--check')).toContain('is current');
      expect(spawnSync(process.execPath, [script, '--broken', 'monorepo-php-node/web']).status).toBe(1);
      writeFileSync(join(fixture, 'catalog.json'), '{}');
      expect(spawnSync(process.execPath, [script, '--check']).status).toBe(1);
      run('--broken', '');
      expect(run('--check')).toContain('is current');
      rmSync(join(fixture, 'doubles/monorepo-php-node/web/double.json'));
      expect(spawnSync(process.execPath, [script]).status).toBe(1);
    } finally {
      rmSync(fixture, { recursive: true, force: true });
    }
  });
});
