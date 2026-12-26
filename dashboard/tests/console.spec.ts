import { expect, test, type Page } from "@playwright/test";

const token = "browser-test-operator-token-at-least-32";
async function connect(page: Page) {
    await page.goto("/");
    await page.getByLabel("Operator token").fill(token);
    await page.getByRole("button", { name: "Connect to runtime" }).click();
    await expect(
        page.getByRole("heading", { name: "Agent processes" }),
    ).toBeVisible();
}
async function create(page: Page, name: string, program: string) {
    await page.getByLabel("Agent name", { exact: true }).fill(name);
    await page.getByLabel("Program", { exact: true }).selectOption(program);
    await page.getByRole("button", { name: "Create agent" }).click();
    await expect(
        page.getByRole("heading", { name: "Agent inspector" }),
    ).toBeVisible();
}
test("rejects bad credentials and never persists the operator token", async ({
    page,
}) => {
    await page.goto("/");
    await page
        .getByLabel("Operator token")
        .fill("invalid-operator-token-at-least-32-bytes");
    await page.getByRole("button", { name: "Connect to runtime" }).click();
    await expect(page.getByRole("alert")).toContainText("Credential rejected");
    await connect(page);
    expect(
        await page.evaluate(() => localStorage.length + sessionStorage.length),
    ).toBe(0);
    await page.reload();
    await expect(page.getByLabel("Operator token")).toBeVisible();
});
test("controls live runs, priorities, approvals, traces and recorded benchmarks", async ({
    page,
}) => {
    const errors: string[] = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await connect(page);
    await create(page, "Research review", "waiting");
    await page.getByLabel("Agent priority").selectOption("8");
    await page.getByRole("button", { name: "Start", exact: true }).click();
    await expect(
        page.getByRole("button", { name: "Wake", exact: true }),
    ).toBeVisible();
    await page.getByRole("button", { name: "Pause", exact: true }).click();
    await expect(
        page.getByText("Pause requested", { exact: true }),
    ).toBeVisible();
    await page.getByRole("button", { name: "Wake", exact: true }).click();
    await expect(
        page.getByRole("button", { name: "Resume", exact: true }),
    ).toBeVisible();
    await page.getByRole("button", { name: "Resume", exact: true }).click();
    await expect(page.locator(".detail .badge")).toHaveText("Completed");
    await expect(page.locator(".detail .trace").first()).toBeVisible();
    await create(page, "Budget calculation", "calculator");
    await page.getByRole("button", { name: "Start", exact: true }).click();
    await expect(
        page.getByText("Approval required", { exact: true }),
    ).toBeVisible();
    await page.getByRole("button", { name: "Review operation" }).click();
    await expect(
        page.getByRole("heading", { name: "Approval inbox" }),
    ).toBeVisible();
    await page.getByRole("button", { name: "Approve & wake" }).click();
    await expect(
        page.getByRole("heading", { name: "Nothing waiting for review" }),
    ).toBeVisible();
    await page.getByRole("button", { name: "Agents", exact: true }).click();
    await create(page, "Inference sample", "inference");
    await page.getByRole("button", { name: "Start", exact: true }).click();
    await expect(page.locator(".detail .badge")).toHaveText("Completed");
    await expect(page.locator(".detail .trace")).toHaveCount(3);
    await page.getByRole("button", { name: "Runtime", exact: true }).click();
    await page.getByLabel("Scheduling policy").selectOption("priority");
    await expect(page.getByLabel("Scheduling policy")).toHaveValue("priority");
    await page.getByRole("button", { name: "Benchmarks", exact: true }).click();
    await expect(
        page.getByRole("heading", { name: "Scheduling comparison" }),
    ).toBeVisible();
    await expect(page.getByText("2026-12-21", { exact: false })).toBeVisible();
    await page.getByRole("button", { name: "Agents", exact: true }).click();
    await page.getByRole("button", { name: "Close inspector" }).click();
    await page.screenshot({
        path: "test-results/console-desktop.png",
        fullPage: true,
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(
        page.getByRole("button", { name: "Create agent" }),
    ).toBeVisible();
    expect(
        await page.evaluate(
            () => document.documentElement.scrollWidth <= window.innerWidth,
        ),
    ).toBe(true);
    await page.screenshot({
        path: "test-results/console-mobile.png",
        fullPage: true,
    });
    await page.getByRole("button", { name: "Disconnect", exact: true }).click();
    await expect(page.getByLabel("Operator token")).toBeVisible();
    expect(errors).toEqual([]);
});
