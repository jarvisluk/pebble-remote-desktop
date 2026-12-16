import SwiftUI

struct ContentView: View {
    @AppStorage("pebbleRemoteHostURL") private var hostURLString = "http://192.168.31.86:7890"
    @State private var draftHostURL = "http://192.168.31.86:7890"
    @State private var showHostSheet = false
    @State private var reloadToken = UUID()
    @State private var isLoading = true
    @State private var lastError: String?

    private var activeURL: URL {
        let trimmed = hostURLString.trimmingCharacters(in: .whitespacesAndNewlines)
        if let u = URL(string: trimmed), u.scheme != nil, u.host != nil {
            return u
        }
        return URL(string: "http://192.168.31.86:7890")!
    }

    var body: some View {
        ZStack(alignment: .bottomTrailing) {
            Color(red: 0.05, green: 0.06, blue: 0.09)
                .ignoresSafeArea()

            RemoteWebView(
                url: activeURL,
                reloadToken: reloadToken,
                isLoading: $isLoading,
                lastError: $lastError
            )
            .ignoresSafeArea(edges: .bottom)

            if let err = lastError {
                VStack(spacing: 12) {
                    Image(systemName: "wifi.exclamationmark")
                        .font(.system(size: 30, weight: .semibold))
                        .foregroundStyle(.orange)
                    Text("无法连接到宿主机")
                        .font(.headline)
                    Text("\(activeURL.absoluteString)\n\(err)")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                    HStack(spacing: 12) {
                        Button("重试") {
                            reloadToken = UUID()
                        }
                        .buttonStyle(.borderedProminent)
                        Button("更改地址") {
                            draftHostURL = hostURLString
                            showHostSheet = true
                        }
                        .buttonStyle(.bordered)
                    }
                }
                .padding(20)
                .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 16))
                .padding(24)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }

            HStack(spacing: 8) {
                if isLoading {
                    ProgressView()
                        .tint(.white)
                        .scaleEffect(0.8)
                }
                Button {
                    reloadToken = UUID()
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 13, weight: .semibold))
                        .padding(9)
                        .background(.ultraThinMaterial, in: Circle())
                }
                Button {
                    draftHostURL = hostURLString
                    showHostSheet = true
                } label: {
                    Image(systemName: "server.rack")
                        .font(.system(size: 13, weight: .semibold))
                        .padding(9)
                        .background(.ultraThinMaterial, in: Circle())
                }
            }
            .foregroundStyle(.white)
            .padding(.trailing, 14)
            .padding(.bottom, 14)
        }
        .sheet(isPresented: $showHostSheet) {
            NavigationStack {
                Form {
                    Section("宿主机地址") {
                        TextField("http://192.168.31.86:7890", text: $draftHostURL)
                            .keyboardType(.URL)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                    }
                    Section("快捷预设") {
                        Button("Mac Mini 局域网 (192.168.31.86:7890)") {
                            draftHostURL = "http://192.168.31.86:7890"
                        }
                        Button("Mac Mini mDNS (Junrongs-Mac-mini.local:7890)") {
                            draftHostURL = "http://Junrongs-Mac-mini.local:7890"
                        }
                    }
                }
                .navigationTitle("连接设置")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("取消") { showHostSheet = false }
                    }
                    ToolbarItem(placement: .confirmationAction) {
                        Button("连接") {
                            hostURLString = draftHostURL.trimmingCharacters(in: .whitespacesAndNewlines)
                            reloadToken = UUID()
                            showHostSheet = false
                        }
                    }
                }
            }
            .presentationDetents([.medium])
        }
    }
}
