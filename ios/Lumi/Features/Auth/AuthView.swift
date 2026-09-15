import SwiftUI

/*
 * Sign in or register. The brand first and a form second: the mark and the
 * wordmark over the orbs, and one Liquid Glass card that bends them. The
 * card holds the two modes as a segmented control, a phone field that
 * already knows the country, and a password the person can look at. The
 * server is the one compiled in.
 */
struct AuthView: View {
    @Environment(Session.self) private var session
    @State private var register = false
    @State private var digits = ""
    @State private var password = ""
    @State private var name = ""
    @State private var showPassword = false
    @State private var error = ""
    @State private var busy = false
    @FocusState private var focus: Field?

    private enum Field { case name, phone, password }

    private var canSubmit: Bool {
        digits.count == 9 && !password.isEmpty && (!register || password.count >= 6) && !busy
    }

    var body: some View {
        ZStack {
            Wash()
            ScrollView {
                VStack(spacing: 0) {
                    Spacer(minLength: 60)
                    Mark(size: 64)
                    Text("Lumi")
                        .font(.system(size: 30, weight: .semibold, design: .default))
                        .padding(.top, 14)
                    Text("Уход, подобранный под вашу кожу — из того, что есть на полке.")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                        .padding(.horizontal, 24)
                        .padding(.top, 6)

                    card
                        .padding(.top, 26)
                        .padding(.horizontal, 20)

                    Text("Lumi · Душанбе")
                        .font(.caption2)
                        .foregroundStyle(.tertiary)
                        .padding(.top, 18)
                    Spacer(minLength: 40)
                }
            }
            .scrollDismissesKeyboard(.interactively)
        }
    }

    private var card: some View {
        VStack(alignment: .leading, spacing: 14) {
            Picker("", selection: $register) {
                Text("Вход").tag(false)
                Text("Регистрация").tag(true)
            }
            .pickerStyle(.segmented)
            .onChange(of: register) { _, _ in error = "" }

            if register {
                field("Имя") {
                    TextField("Как к вам обращаться", text: $name)
                        .textContentType(.name)
                        .focused($focus, equals: .name)
                        .submitLabel(.next)
                        .onSubmit { focus = .phone }
                }
            }

            field("Телефон") {
                HStack(spacing: 8) {
                    Text("+992").font(.body.weight(.medium))
                    TextField("900 00 00 00", text: Binding(
                        get: { groupedPhone(digits) },
                        set: { digits = phoneDigits($0) }
                    ))
                    .keyboardType(.numberPad)
                    .textContentType(.telephoneNumber)
                    .focused($focus, equals: .phone)
                }
            }

            field("Пароль", hint: register ? "Не короче 6 символов" : nil) {
                HStack {
                    Group {
                        if showPassword {
                            TextField("••••••••", text: $password)
                        } else {
                            SecureField("••••••••", text: $password)
                        }
                    }
                    .textContentType(register ? .newPassword : .password)
                    .focused($focus, equals: .password)
                    .submitLabel(.go)
                    .onSubmit { submit() }
                    Button { showPassword.toggle() } label: {
                        Image(systemName: showPassword ? "eye.slash" : "eye").foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                }
            }

            if !error.isEmpty { Notice(text: error, tone: .danger) }

            PrimaryButton(title: register ? "Создать аккаунт" : "Войти", full: true, enabled: canSubmit, busy: busy) { submit() }
                .padding(.top, 2)
        }
        .padding(18)
        .glassCard(radius: 28)
    }

    private func field<Content: View>(_ label: String, hint: String? = nil, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(label).font(.caption).foregroundStyle(.secondary).padding(.leading, 4)
            content()
                .padding(.horizontal, 14)
                .frame(minHeight: 48)
                .background(Color(.systemBackground).opacity(0.75), in: .rect(cornerRadius: 16))
                .overlay(RoundedRectangle(cornerRadius: 16).strokeBorder(.quaternary, lineWidth: 1))
            if let hint { Text(hint).font(.caption).foregroundStyle(.tertiary).padding(.leading, 4) }
        }
    }

    private func submit() {
        guard canSubmit else { return }
        focus = nil
        busy = true
        error = ""
        Task {
            defer { busy = false }
            do {
                let full = "992" + digits
                let response = register
                    ? try await session.api.register(phone: full, password: password, name: name.trimmingCharacters(in: .whitespaces))
                    : try await session.api.login(phone: full, password: password)
                session.signIn(response)
            } catch let e as APIError {
                error = e.message
            } catch {
                self.error = "Сервер не отвечает — проверьте сеть"
            }
        }
    }
}
