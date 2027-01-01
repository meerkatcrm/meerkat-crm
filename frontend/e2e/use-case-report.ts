import type { FullResult, Reporter, Suite } from '@playwright/test/reporter';
import { readdirSync } from 'node:fs';
import path from 'node:path';
import { useCases } from './use-cases';

const TAG = /^@(\d{3}-US\d+)$/;
const ROOT = path.join(__dirname, '../..');

/** Names of all test files outside the E2E suite, to check the ones `noE2E` names. */
function lowerLevelTestFiles(): Set<string> {
  return new Set(
    ['frontend/src', 'backend'].flatMap((dir) =>
      readdirSync(path.join(ROOT, dir), { recursive: true, encoding: 'utf8' }).map((file) => path.basename(file))
    )
  );
}

/**
 * `yarn use-cases`: prints, as markdown, which E2E tests claim which use case, without running
 * them. Fails when the catalogue and the tests do not agree. The counts are claims: a tag says
 * what a test is for, not how well it checks it.
 */
export default class UseCaseReport implements Reporter {
  private tests: { where: string; ids: string[] }[] = [];

  printsToStdio() {
    return true;
  }

  onBegin(_config: unknown, suite: Suite) {
    this.tests = suite
      .allTests()
      .filter((test) => !test.location.file.endsWith('.setup.ts'))
      .map((test) => ({
        where: `${path.basename(test.location.file)}:${test.location.line} ${test.title}`,
        ids: test.tags.flatMap((tag) => TAG.exec(tag)?.[1] ?? []),
      }));
  }

  async onEnd(result: FullResult) {
    const count = (id: string) => this.tests.filter((test) => test.ids.includes(id)).length;
    const known = new Set(useCases.map((u) => u.id));
    const files = lowerLevelTestFiles();
    const problems: string[] = [];

    if (this.tests.length === 0) problems.push('No tests found');
    for (const { where, ids } of this.tests) {
      if (ids.length === 0) problems.push(`No use case: ${where}`);
      for (const id of ids) if (!known.has(id)) problems.push(`Unknown use case ${id}: ${where}`);
    }
    for (const { id, title, priority, noE2E, status } of useCases) {
      const name = `${id} ${title}`;
      if (status === 'deprecated') {
        if (count(id) > 0) problems.push(`Deprecated, but has an E2E test: ${name}`);
        continue;
      }
      if (noE2E) {
        if (priority === 'P1') problems.push(`P1 needs an E2E test, not a reason: ${name}`);
        if (count(id) > 0) problems.push(`Has an E2E test now, so remove noE2E: ${name}`);
        for (const file of noE2E.match(/[\w.-]+(?:_test\.go|\.test\.tsx?)/g) ?? []) {
          if (!files.has(file)) problems.push(`${file} does not exist: ${name}`);
        }
      } else if (count(id) === 0) {
        problems.push(`No E2E test${priority === 'P1' ? '' : ' and no noE2E reason'}: ${name}`);
      }
    }

    const active = useCases.filter((u) => u.status !== 'deprecated');
    const covered = active.filter((u) => count(u.id) > 0).length;
    console.log(
      [
        '# Use cases',
        '',
        `${active.length} use cases, ${covered} with E2E tests. ${this.tests.length} E2E tests.`,
        '',
        '| ID | Use case | Priority | E2E tests |',
        '| --- | --- | --- | --- |',
        ...active.map((u) => `| ${u.id} | ${u.title} | ${u.priority} | ${count(u.id) || (u.noE2E ?? '**none**')} |`),
        ...(problems.length > 0 ? ['', '## Problems', '', ...problems.map((p) => `- ${p}`)] : []),
      ].join('\n')
    );
    return { status: problems.length > 0 ? ('failed' as const) : result.status };
  }
}
