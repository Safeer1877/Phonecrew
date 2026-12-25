// The smallest useful test app: two fields, two buttons, one line of result.
import SwiftUI

@main
struct CrewApp: App {
    var body: some Scene {
        WindowGroup { CrewView() }
    }
}

struct CrewView: View {
    // phonecrew starts the app with "-BACKEND_URL <address>", which iOS turns
    // into a UserDefaults setting for this launch only.
    private let backend = UserDefaults.standard.string(forKey: "BACKEND_URL") ?? "http://localhost:3000"

    @State private var email = ""
    @State private var password = ""
    @State private var result = "Ready"

    var body: some View {
        VStack(spacing: 16) {
            TextField("Email", text: $email)
                .accessibilityLabel("Email")
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
            SecureField("Password", text: $password)
                .accessibilityLabel("Password")
            Button("Clock in") { send("clock-in") }
            Button("Approve") { send("approve") }
            Text(result)
            Spacer()
        }
        .textFieldStyle(.roundedBorder)
        .padding()
    }

    private func send(_ action: String) {
        guard let url = URL(string: "\(backend)/\(action)") else {
            result = "Bad address: \(backend)"
            return
        }
        var request = URLRequest(url: url)
        request.httpMethod = "POST"
        let login = Data("\(email):\(password)".utf8).base64EncodedString()
        request.setValue("Basic \(login)", forHTTPHeaderField: "Authorization")
        Task { @MainActor in
            do {
                let (data, _) = try await URLSession.shared.data(for: request)
                result = String(decoding: data, as: UTF8.self)
            } catch {
                result = "Failed: \(error.localizedDescription)"
            }
        }
    }
}
