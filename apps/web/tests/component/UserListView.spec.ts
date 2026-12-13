import { flushPromises } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import UserListView from "@/views/user-list/UserListView.vue";
import { createTestAppContext } from "../helpers/test-app-context";

vi.mock("@/api/auth", () => ({
  getUserList: async () => ({
    code: 200,
    data: {
      total: 4,
      user_list: [
        { code: "guest", chat_limit: 5 },
        { code: "guest", chat_limit: 0 },
        { code: "guest", chat_limit: null },
        { code: "vip_user", chat_limit: 0 },
      ],
    },
  }),
}));

describe("UserListView chat access", () => {
  it.each(["en-US", "zh-CN"] as const)(
    "shows guest access instead of a message count in %s",
    async (locale) => {
      const { mount, i18n } = createTestAppContext({ locale });
      const wrapper = mount(UserListView, {
        global: {
          stubs: { PiiWatermark: { template: "<div><slot /></div>" } },
        },
      });
      try {
        await flushPromises();
        const { t } = i18n.global;
        expect(i18n.global.te("user.chatAllowed", locale)).toBe(true);
        expect(i18n.global.te("user.chatBlocked", locale)).toBe(true);
        const column = wrapper
          .findAll(".user-table thead th")
          .findIndex((cell) => cell.text() === t("user.chatLimit"));
        expect(column).toBeGreaterThanOrEqual(0);
        const access = wrapper
          .findAll(".el-table__row")
          .map((row) => row.findAll("td")[column]?.text());
        expect(access).toEqual([
          t("user.chatAllowed"),
          t("user.chatBlocked"),
          "-",
          t("user.unlimited"),
        ]);
      } finally {
        wrapper.unmount();
      }
    }
  );
});
