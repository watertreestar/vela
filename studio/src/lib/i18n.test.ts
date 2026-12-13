import { describe, expect, it } from "vitest";
import { errorSurface, translateError, translateUserAction, type ErrorLike } from "./i18n";

describe("i18n auth errors", () => {
  it("shows the credential error instead of the generic request failure key", () => {
    expect(translateError({
      status: 401,
      code: "AUTH_INVALID_CREDENTIALS",
      messageKey: "errors.request.failed",
      message: "invalid username or password",
    })).toBe("用户名或密码不正确，或账号已停用");
    expect(translateError({ code: "REQUEST_FAILED", messageKey: "errors.request.failed" })).toBe("请求失败");
  });

  it("translates authentication and authorization errors", () => {
    const required: ErrorLike = {
      code: "AUTH_REQUIRED",
      status: 401,
      messageKey: "errors.auth.required",
      userActionKey: "actions.signIn",
    };
    const forbidden: ErrorLike = {
      code: "AUTH_FORBIDDEN",
      status: 403,
      messageKey: "errors.auth.forbidden",
      userActionKey: "actions.requestPermission",
    };

    expect(translateError(required)).toBe("请先登录后再继续");
    expect(translateUserAction(required)).toBe("请登录后重试");
    expect(errorSurface(required)).toBe("alert");
    expect(translateError(forbidden)).toBe("当前账号没有执行该操作的权限");
    expect(translateUserAction(forbidden)).toBe("请联系管理员开通所需权限");
    expect(errorSurface(forbidden)).toBe("toast");
    expect(translateError({ code: "AUTH_PASSWORD_CHANGE_REQUIRED", status: 403 })).toBe("请先修改初始或重置密码后再继续操作");
  });
});
