// Los ayudantes vienen con el kit, junto con la versión de SALE con la que se prueban.
import { expect, type Page } from "@playwright/test";
import { openMerchantScreen } from "../kit/e2e/sale";

export * from "../kit/e2e/sale";

const BOARD = "http://localhost:8780";

async function teamPoint(page: Page, module: string) {
  const response = await page.request.get("/api/merchant/qrs");
  if (!response.ok()) return "";
  const { qrs } = (await response.json()) as { qrs: { id: string; team_modules: string[] }[] };
  return qrs.find((qr) => qr.team_modules.includes(module))?.id ?? "";
}

export async function openTeamScreen(page: Page, module: string) {
  await openMerchantScreen(page, module);
  let point = "";
  await expect
    .poll(
      async () => {
        point = await teamPoint(page, module);
        return point !== "";
      },
      { timeout: 30_000 },
    )
    .toBe(true);
  await page.addInitScript(() => sessionStorage.setItem("cobros-en-el-navegador", ""));
  await page.goto(`/comercio/cobrar/modulo/${module}?qr=${point}`);
  return page.frameLocator("iframe");
}

export async function payAsTeam(page: Page) {
  const phone = `56${String(Date.now()).slice(-5)}001`;
  await page.getByLabel("Celular de tu cliente").fill(phone);
  await page.getByRole("checkbox", { name: /aceptó recibir este cobro/ }).check();
  await page.getByRole("button", { name: "Mandar a su banco" }).click();
  await expect(page.getByRole("heading", { name: "Esperando el pago" })).toBeVisible();
  const response = await page.request.post(`${BOARD}/pagar-push`);
  expect(response.ok()).toBe(true);
  await expect(page.getByRole("heading", { name: "Ya te pagaron" })).toBeVisible({
    timeout: 15_000,
  });
}
