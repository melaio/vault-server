// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"github.com/melaio/vault-server/internal/pair"
)

// pageLangs are the languages of the pages Go renders.
var pageLangs = []string{"en", "vi"}

// pageLang is the language of the pages for r: Vietnamese when its
// Accept-Language prefers it to English, English otherwise.
func pageLang(r *http.Request) string {
	lang, best := "en", 0.0
	for _, part := range strings.Split(strings.Join(r.Header.Values("Accept-Language"), ","), ",") {
		tag, params, _ := strings.Cut(part, ";")
		tag, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(tag)), "-")
		if tag != "en" && tag != "vi" {
			continue
		}
		q := 1.0
		if v, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				q = f
			}
		}
		if q > best {
			lang, best = tag, q
		}
	}
	return lang
}

// tr is the English text s in lang; s itself when it has no translation.
func tr(lang, s string) string {
	if lang == "vi" {
		if v, ok := viText[s]; ok {
			return v
		}
	}
	return s
}

// trHTML is the templates' t: the words of a page in lang. key is always a
// literal of a template, so its markup is trusted; args, which take the place
// of its %s, are escaped.
func trHTML(lang, key string, args ...string) template.HTML {
	text := tr(lang, key)
	if len(args) == 0 {
		return template.HTML(text)
	}
	escaped := make([]any, len(args))
	for i, a := range args {
		escaped[i] = template.HTMLEscapeString(a)
	}
	return template.HTML(fmt.Sprintf(text, escaped...))
}

// viText is the pages' Vietnamese, by the English text: titles, the words in
// the templates, notices, and the errors a form can get.
var viText = map[string]string{
	// Titles and the line under them.
	"Set up this server": "Thiết lập server này",
	"Sign in":            "Đăng nhập",
	"Sign in to open your vault on this server.": "Đăng nhập để mở vault của bạn trên server này.",
	"Reset your password":                        "Đặt lại mật khẩu",
	"Set a new password":                         "Đặt mật khẩu mới",
	"Enter your code":                            "Nhập mã của bạn",
	"Create your account":                        "Tạo tài khoản",
	"Your password":                              "Mật khẩu của bạn",
	"Connect a browser":                          "Kết nối trình duyệt",
	"Check your email":                           "Kiểm tra email của bạn",
	"Sign in the Melaio app":                     "Đăng nhập app Melaio",
	"Two-step verification":                      "Xác minh hai bước",

	// Shared by several pages.
	"Email":                                 "Email",
	"Name":                                  "Tên",
	"Password":                              "Mật khẩu",
	"Password (at least 12 characters)":     "Mật khẩu (ít nhất 12 ký tự)",
	"New password (at least 12 characters)": "Mật khẩu mới (ít nhất 12 ký tự)",
	"Code":                                  "Mã",
	"Allow":                                 "Cho phép",
	"Deny":                                  "Từ chối",
	"Cancel":                                "Huỷ",
	"Close":                                 "Đóng",
	"Continue":                              "Tiếp tục",
	"Start again":                           "Bắt đầu lại",
	"Signed in as %s.":                      "Đăng nhập là %s.",
	"Create the password":                   "Tạo mật khẩu",
	"Enter the 6-digit code from your authenticator app, or one of your backup codes.": "Nhập mã 6 số từ ứng dụng xác thực, hoặc một mã dự phòng của bạn.",

	// SCR-AUTH-APP-SIGNIN
	"A page on another site opened this sign-in of the Melaio app on this computer, as <strong>%s</strong>.": "Một trang ở site khác đã mở yêu cầu đăng nhập app Melaio trên máy này, với tài khoản <strong>%s</strong>.",
	"Allow it only if you just started signing in from the Melaio app.":                                      "Chỉ cho phép nếu bạn vừa bắt đầu đăng nhập từ app Melaio.",

	// SCR-AUTH-SETUP
	"This server has no account yet. Create its first admin with the setup token from the server's log.": "Server này chưa có tài khoản nào. Tạo admin đầu tiên bằng setup token trong log của server.",
	"Setup token":      "Setup token",
	"Create the admin": "Tạo admin",

	// SCR-AUTH-SIGNIN
	"Forgot password?":     "Quên mật khẩu?",
	"New to Melaio Vault?": "Mới dùng Melaio Vault?",
	"Create an account":    "Tạo tài khoản",

	// SCR-AUTH-FORGOT
	"This server can't send email, so it can't mail you a reset link. Ask the admin of this server for help.":             "Server này không gửi được email nên không thể gửi link đặt lại mật khẩu. Hãy nhờ admin của server.",
	"If <strong>%s</strong> has an account here, we sent it a link to set a new password. The link works for 30 minutes.": "Nếu <strong>%s</strong> có tài khoản ở đây, chúng tôi đã gửi link đặt mật khẩu mới tới địa chỉ đó. Link dùng được trong 30 phút.",
	"No email? Check your spam folder, or": "Không thấy email? Xem thư mục spam, hoặc",
	"ask again":                            "yêu cầu lại",
	"Enter your account's email. We'll send you a link to set a new password.": "Nhập email của tài khoản. Chúng tôi sẽ gửi link để đặt mật khẩu mới.",
	"Send the reset link": "Gửi link đặt lại",
	"This resets your Melaio sign-in password only. Your vault's master password stays the same: nobody, this server included, can reset it.": "Việc này chỉ đặt lại mật khẩu đăng nhập Melaio. Master password của vault giữ nguyên: không ai, kể cả server này, đặt lại được.",
	"Remembered it?":  "Đã nhớ ra?",
	"Back to sign in": "Về trang đăng nhập",

	// SCR-AUTH-RESET
	"Set a new password for <strong>%s</strong>. You'll be signed out everywhere, then sign in with it.": "Đặt mật khẩu mới cho <strong>%s</strong>. Bạn sẽ bị đăng xuất ở mọi nơi, rồi đăng nhập lại bằng mật khẩu mới.",
	"Set the new password":                         "Đặt mật khẩu mới",
	"Your vault's master password stays the same.": "Master password của vault giữ nguyên.",

	// SCR-AUTH-SIGNUP
	"Your account is waiting for an admin to approve it.":                                       "Tài khoản của bạn đang chờ admin duyệt.",
	"We created <strong>%s</strong>. You can sign in once an admin of this server approves it.": "Chúng tôi đã tạo <strong>%s</strong>. Bạn đăng nhập được sau khi admin của server này duyệt.",
	"This page shows it as soon as it happens.":                                                 "Trang này sẽ báo ngay khi được duyệt.",
	"<strong>An admin approved your account.</strong> You can sign in now as %s.":               "<strong>Admin đã duyệt tài khoản của bạn.</strong> Bạn có thể đăng nhập ngay bằng %s.",
	"Ask the admin of this server for a new invite link.":                                       "Hãy xin admin của server này một link mời mới.",
	"Sign-up needs an invite from your admin.":                                                  "Cần có lời mời của admin để đăng ký.",
	"You're invited as <strong>%s</strong>.":                                                    "Bạn được mời với địa chỉ <strong>%s</strong>.",
	"Create the account":                                                                        "Tạo tài khoản",
	"Already have an account?":                                                                  "Đã có tài khoản?",

	// SCR-AUTH-VERIFY
	"We sent a 6-digit code to <strong>%s</strong>. Enter it to finish creating your account.": "Chúng tôi đã gửi mã 6 số tới <strong>%s</strong>. Nhập mã để hoàn tất tạo tài khoản.",
	"Verify and create the account":  "Xác minh và tạo tài khoản",
	"The code works for 10 minutes.": "Mã dùng được trong 10 phút.",

	// SCR-AUTH-PASSWORD
	"Current password":    "Mật khẩu hiện tại",
	"Change the password": "Đổi mật khẩu",
	"This account has no Melaio password yet. Create one to open the vault with it: it is your Melaio sign-in password, not the vault's master password, and Melaio never stores it in your vault.": "Tài khoản này chưa có mật khẩu Melaio. Hãy tạo mật khẩu để mở vault: đây là mật khẩu đăng nhập Melaio, không phải master password của vault, và Melaio không bao giờ lưu nó trong vault của bạn.",
	"Sign out": "Đăng xuất",

	// SCR-AUTH-TWO-FACTOR
	"Keep these backup codes somewhere safe. Each one works once, in place of a code from your app. They are shown only now.": "Hãy cất các mã dự phòng này ở nơi an toàn. Mỗi mã dùng được một lần, thay cho mã từ ứng dụng. Chúng chỉ hiện lúc này.",
	"I saved them": "Tôi đã lưu",
	"Scan this code with your authenticator app, or type the key in it. Then enter the 6-digit code the app shows.": "Quét mã này bằng ứng dụng xác thực, hoặc gõ khoá vào ứng dụng. Sau đó nhập mã 6 số mà ứng dụng hiện.",
	"QR code for your authenticator app": "Mã QR cho ứng dụng xác thực",
	"Key":                                "Khoá",
	"Turn on":                            "Bật",
	"Two-step verification is on.":       "Xác minh hai bước đang bật.",
	"New backup codes replace the ones you have.": "Mã dự phòng mới thay cho các mã bạn đang có.",
	"Make new backup codes":                       "Tạo mã dự phòng mới",
	"Turning it off also ends your backup codes.": "Tắt đi thì các mã dự phòng cũng hết hiệu lực.",
	"Turn off": "Tắt",
	"This account has no Melaio password yet.": "Tài khoản này chưa có mật khẩu Melaio:",
	"Create one": "tạo mật khẩu",
	"first.":     "trước đã.",
	"Two-step verification is off. Turn it on with an authenticator app on your phone.": "Xác minh hai bước đang tắt. Bật bằng ứng dụng xác thực trên điện thoại của bạn.",

	// SCR-PAIR-CONNECT
	"Melaio Vault wants to become a device of %s.": "Melaio Vault muốn trở thành một thiết bị của %s.",
	"Browser":     "Trình duyệt",
	"Fingerprint": "Vân tay",
	"Set a password to sign in to Melaio Vault.": "Đặt mật khẩu để đăng nhập Melaio Vault.",
	"Not you?":                     "Không phải bạn?",
	"Sign in with another account": "Đăng nhập bằng tài khoản khác",

	"Connecting a new browser extension or app is turned off on this server.":                                         "Server này đã tắt việc kết nối extension trình duyệt hoặc app mới.",
	"Browsers that are already connected keep working. Ask the admin of this server if you need to connect this one.": "Các trình duyệt đã kết nối vẫn hoạt động. Hãy nhờ admin của server nếu bạn cần kết nối trình duyệt này.",

	// Notices.
	"Your password is changed. Sign in with the new one.":     "Đã đổi mật khẩu. Hãy đăng nhập bằng mật khẩu mới.",
	"Your password is changed.":                               "Đã đổi mật khẩu.",
	"Two-step verification is off.":                           "Xác minh hai bước đã tắt.",
	"You have new backup codes. The old ones no longer work.": "Bạn đã có mã dự phòng mới. Các mã cũ không dùng được nữa.",

	// Errors shown on a page; a JSON answer keeps the English text.
	"something went wrong":                                                "Đã có lỗi xảy ra",
	"that request came from another site":                                 "Yêu cầu đó đến từ một site khác",
	"couldn't send the code email: try again":                             "Chưa gửi được email chứa mã: hãy thử lại",
	"this server can't send email: ask the admin of this server for help": "Server này không gửi được email: hãy nhờ admin của server",
	"sign in first":                                                       "Hãy đăng nhập trước",
	"that email or password isn't right":                                  "Email hoặc mật khẩu không đúng",
	"too many failed attempts: try again in 15 minutes":                   "Sai quá nhiều lần: hãy thử lại sau 15 phút",
	"that password isn't right":                                           "Mật khẩu không đúng",
	"that setup token isn't valid":                                        "Setup token không hợp lệ",
	"enter a valid email address":                                         "Hãy nhập một địa chỉ email hợp lệ",
	"a name is at most 80 characters":                                     "Tên dài tối đa 80 ký tự",
	"there's already an account with that email":                          "Email này đã có tài khoản",
	"you need an invite link to create an account":                        "Bạn cần link mời để tạo tài khoản",
	"this invite link has expired or was already used":                    "Link mời này đã hết hạn hoặc đã được dùng",
	"this account already has a Melaio password":                          "Tài khoản này đã có mật khẩu Melaio",
	"your account is waiting for an admin":                                "Tài khoản của bạn đang chờ admin duyệt",
	"too many sign-ups are waiting: try again later":                      "Đang có quá nhiều đăng ký chờ: hãy thử lại sau",
	"that code isn't right or has expired":                                "Mã không đúng hoặc đã hết hạn",
	"too many wrong codes: start the sign-up again":                       "Nhập sai mã quá nhiều lần: hãy đăng ký lại từ đầu",
	"that sign-in has expired: sign in again":                             "Lần đăng nhập đó đã hết hạn: hãy đăng nhập lại",
	"too many wrong codes: sign in again":                                 "Nhập sai mã quá nhiều lần: hãy đăng nhập lại",
	"use at least 12 characters":                                          "Hãy dùng ít nhất 12 ký tự",
	"this reset link has expired or was already used: ask for a new one":  "Link đặt lại này đã hết hạn hoặc đã được dùng: hãy yêu cầu link mới",
	"this server has reached its user limit: ask your admin to add seats": "Server này đã hết seat: hãy nhờ admin thêm seat",
	"two-step verification is already on":                                 "Xác minh hai bước đã bật rồi",
	"two-step verification is off":                                        "Xác minh hai bước đang tắt",
	"that setup has expired: start again":                                 "Lần thiết lập đó đã hết hạn: hãy bắt đầu lại",
	"that invitation link is incomplete":                                  "Link mời không đầy đủ",
	"this invitation doesn't exist":                                       "Lời mời này không tồn tại",
	"this invitation was already used":                                    "Lời mời này đã được dùng",
	"this invitation has expired":                                         "Lời mời này đã hết hạn",

	// What SCR-PAIR-CONNECT says when a step is refused.
	"The extension sent no usable key.":                                                   "Extension không gửi khoá dùng được.",
	"The extension sent no PKCE challenge.":                                               "Extension không gửi PKCE challenge.",
	"This account has no Melaio password yet: create one, and the browser pairs with it.": "Tài khoản này chưa có mật khẩu Melaio: hãy tạo mật khẩu để kết nối trình duyệt.",
	"That Melaio password isn't right.":                                                   "Mật khẩu Melaio không đúng.",
	"That code isn't right or has expired.":                                               "Mã không đúng hoặc đã hết hạn.",
	"Too many failed attempts. Try again in 15 minutes.":                                  "Sai quá nhiều lần. Hãy thử lại sau 15 phút.",
	"That took too long. Enter your password again.":                                      "Đã quá thời gian. Hãy nhập lại mật khẩu.",
	"that extension may not pair with this server":                                        "Extension đó không được phép kết nối với server này",
	fmt.Sprintf("an account keeps %d browsers — revoke one first", pair.DeviceLimit):      fmt.Sprintf("Mỗi tài khoản giữ tối đa %d trình duyệt — hãy thu hồi một trình duyệt trước", pair.DeviceLimit),
}
