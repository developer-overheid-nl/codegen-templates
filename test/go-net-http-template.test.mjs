import assert from "node:assert/strict";
import { copyFileSync, mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import test from "node:test";

const repositoryRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const templateDirectory = join(repositoryRoot, "go-net-http-template");
const fixtures = join(repositoryRoot, "test", "fixtures", "go-net-http");
const specification = join(fixtures, "validation.openapi.json");

const run = (command, args, cwd) => {
  const result = spawnSync(command, args, { cwd, encoding: "utf8", stdio: "pipe" });
  assert.equal(result.status, 0, `${command} ${args.join(" ")} failed\n${result.stdout ?? ""}\n${result.stderr ?? ""}`);
  return result;
};

test("a generated Go app has no dependencies and validates parameters, bodies and uploads", { timeout: 300_000 }, () => {
  const outputDirectory = mkdtempSync(join(tmpdir(), "go-net-http-template-test-"));

  run(
    "npx",
    [
      "-y",
      "@openapitools/openapi-generator-cli@2.40.1",
      "generate",
      "-i",
      specification,
      "-g",
      "go-server",
      "-o",
      outputDirectory,
      "-t",
      templateDirectory,
      "-c",
      join(templateDirectory, "generator-config.yaml"),
      "--additional-properties=packageName=api_client,sourceFolder=pkg/api_client,serverPort=1337",
      "--git-host",
      "github.com",
      "--git-user-id",
      "developer-overheid-nl",
      "--git-repo-id",
      "generated-api-go",
    ],
    repositoryRoot,
  );
  copyFileSync(specification, join(outputDirectory, "api", "openapi.json"));
  run("gofmt", ["-w", "."], outputDirectory);

  assert.doesNotMatch(readFileSync(join(outputDirectory, "go.mod"), "utf8"), /\brequire\b/);

  copyFileSync(join(fixtures, "validation_test.go"), join(outputDirectory, "pkg", "api_client", "validation_test.go"));
  run("go", ["build", "./..."], outputDirectory);
  run("go", ["vet", "./..."], outputDirectory);
  run("go", ["test", "-count=1", "./..."], outputDirectory);
});
