<?php

use DeployDoubles\Checks\CommitResolver;

function noEnv(): Closure
{
    return static fn (string $name): ?string => null;
}

it('resolves each platform variable', function (string $var) {
    $sha = str_repeat('b', 40);
    $env = static fn (string $name): ?string => $name === $var ? strtoupper($sha) : null;

    expect((new CommitResolver(tempDir(), $env))->resolve())->toBe($sha);
})->with(CommitResolver::ENV_VARS);

it('prefers platform variables over REVISION and .git', function () {
    $dir = tempDir();
    file_put_contents($dir.'/REVISION', str_repeat('c', 40));
    $env = static fn (string $name): ?string => $name === 'DEPLOY_COMMIT' ? str_repeat('d', 40) : null;

    expect((new CommitResolver($dir, $env))->resolve())->toBe(str_repeat('d', 40));
});

it('reads a REVISION file', function () {
    $dir = tempDir();
    file_put_contents($dir.'/REVISION', str_repeat('c', 40)."\n");

    expect((new CommitResolver($dir, noEnv()))->resolve())->toBe(str_repeat('c', 40));
});

it('reads a detached .git/HEAD', function () {
    $dir = tempDir();
    mkdir($dir.'/.git');
    file_put_contents($dir.'/.git/HEAD', str_repeat('e', 40)."\n");

    expect((new CommitResolver($dir, noEnv()))->resolve())->toBe(str_repeat('e', 40));
});

it('follows one ref indirection to a loose ref', function () {
    $dir = tempDir();
    mkdir($dir.'/.git/refs/heads', 0777, true);
    file_put_contents($dir.'/.git/HEAD', "ref: refs/heads/main\n");
    file_put_contents($dir.'/.git/refs/heads/main', str_repeat('f', 40)."\n");

    expect((new CommitResolver($dir, noEnv()))->resolve())->toBe(str_repeat('f', 40));
});

it('falls back to packed-refs', function () {
    $dir = tempDir();
    mkdir($dir.'/.git');
    file_put_contents($dir.'/.git/HEAD', "ref: refs/heads/main\n");
    file_put_contents($dir.'/.git/packed-refs', "# pack-refs with: peeled fully-peeled sorted\n".str_repeat('1', 40)." refs/heads/other\n".str_repeat('2', 40)." refs/heads/main\n^".str_repeat('3', 40)."\n");

    expect((new CommitResolver($dir, noEnv()))->resolve())->toBe(str_repeat('2', 40));
});

it('follows a .git file pointing at the real git directory', function () {
    $dir = tempDir();
    $real = tempDir();
    file_put_contents($real.'/HEAD', str_repeat('9', 40));
    file_put_contents($dir.'/.git', 'gitdir: '.$real."\n");

    expect((new CommitResolver($dir, noEnv()))->resolve())->toBe(str_repeat('9', 40));
});

it('uses the nearest .git above an app in a subfolder', function () {
    $repo = tempDir();
    $app = $repo.'/apps/api';
    mkdir($repo.'/.git/refs/heads', 0777, true);
    mkdir($app, 0777, true);
    file_put_contents($repo.'/.git/HEAD', "ref: refs/heads/main\n");
    file_put_contents($repo.'/.git/refs/heads/main', str_repeat('a', 40)."\n");
    expect((new CommitResolver($app, noEnv()))->resolve())->toBe(str_repeat('a', 40));

    mkdir($repo.'/apps/.git');
    file_put_contents($repo.'/apps/.git/HEAD', str_repeat('b', 40));
    expect((new CommitResolver($app, noEnv()))->resolve())->toBe(str_repeat('b', 40));

    file_put_contents($app.'/REVISION', str_repeat('c', 40));
    expect((new CommitResolver($app, noEnv()))->resolve())->toBe(str_repeat('c', 40));
});

it('reads a relative .git file from the folder that has it', function () {
    $repo = tempDir();
    mkdir($repo.'/real');
    mkdir($repo.'/api');
    file_put_contents($repo.'/real/HEAD', str_repeat('d', 40));
    file_put_contents($repo.'/.git', "gitdir: real\n");

    expect((new CommitResolver($repo.'/api', noEnv()))->resolve())->toBe(str_repeat('d', 40));
});

it('looks above the target of a symlink, not above the symlink', function () {
    $release = tempDir();
    $elsewhere = tempDir();
    mkdir($release.'/.git');
    mkdir($release.'/api');
    file_put_contents($release.'/.git/HEAD', str_repeat('e', 40));
    symlink($release.'/api', $elsewhere.'/current');

    expect((new CommitResolver($elsewhere.'/current', noEnv()))->resolve())->toBe(str_repeat('e', 40));
});

it('names the new release right after the current symlink moves', function () {
    $deploy = tempDir();
    foreach (['one' => 'a', 'two' => 'b'] as $release => $char) {
        mkdir($deploy.'/'.$release.'/.git', 0777, true);
        mkdir($deploy.'/'.$release.'/api');
        file_put_contents($deploy.'/'.$release.'/.git/HEAD', str_repeat($char, 40));
    }
    // Moved by another process, as a deploy does: PHP's own unlink() would clear its path cache.
    $point = static fn (string $release) => exec('ln -sfn '.escapeshellarg($deploy.'/'.$release).' '.escapeshellarg($deploy.'/current'));
    $resolve = static fn (string $path): ?string => (new CommitResolver($deploy.'/current'.$path, noEnv()))->resolve();

    $point('one');
    expect($resolve(''))->toBe(str_repeat('a', 40))
        ->and($resolve('/api'))->toBe(str_repeat('a', 40));

    $point('two');
    expect($resolve('/api'))->toBe(str_repeat('b', 40))
        ->and($resolve(''))->toBe(str_repeat('b', 40));
});

it('looks past an empty .git folder', function () {
    $repo = tempDir();
    mkdir($repo.'/.git');
    mkdir($repo.'/api/.git', 0777, true);
    file_put_contents($repo.'/.git/HEAD', str_repeat('a', 40));

    expect((new CommitResolver($repo.'/api', noEnv()))->resolve())->toBe(str_repeat('a', 40));
});

it('stays silent when open_basedir forbids the folders above the app', function () {
    $app = (string) realpath(tempDir());
    $src = (string) realpath(__DIR__.'/../../src');
    $code = 'require '.var_export($src.'/CommitResolver.php', true).';'
        .'var_dump((new DeployDoubles\\Checks\\CommitResolver('.var_export($app, true).', static fn (string $n): ?string => null))->resolve());';

    exec(sprintf(
        '%s -d open_basedir=%s -d display_errors=1 -d error_reporting=-1 -r %s 2>&1',
        escapeshellarg(PHP_BINARY),
        escapeshellarg($app.':'.$src),
        escapeshellarg($code),
    ), $output, $status);

    expect($status)->toBe(0)
        ->and($output)->toBe(['NULL']);
});

it('treats anything that is not a full hex sha as unresolved', function () {
    $dir = tempDir();
    file_put_contents($dir.'/REVISION', 'v1.2.3 deployed by someone@host');
    $env = static fn (string $name): ?string => $name === 'DEPLOY_COMMIT' ? 'abc123' : null;

    expect((new CommitResolver($dir, $env))->resolve())->toBeNull();
});

it('never runs a git binary', function () {
    $source = file_get_contents(__DIR__.'/../../src/CommitResolver.php');

    expect($source)->not->toMatch('/\b(exec|shell_exec|proc_open|popen|system|passthru)\s*\(/');
});
