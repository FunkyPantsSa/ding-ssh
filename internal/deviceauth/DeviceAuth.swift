import AppKit
import CryptoKit
import LocalAuthentication
import Security

private let item: [String: Any] = [
    kSecClass as String: kSecClassGenericPassword,
    kSecAttrService as String: "com.funkypantssa.ding-ssh.quick-unlock.v1",
    kSecAttrAccount as String: "device"
]

@_cdecl("dingCanVerify")
func canVerify(_ quick: Bool) -> Bool {
    autoreleasepool {
        (!quick || SecureEnclave.isAvailable) &&
            LAContext().canEvaluatePolicy(.deviceOwnerAuthentication, error: nil)
    }
}

private func context(_ reason: UnsafePointer<CChar>) -> LAContext? {
    guard NSRunningApplication.current.isActive, !Thread.isMainThread else { return nil }
    let context = LAContext()
    context.touchIDAuthenticationAllowableReuseDuration = 0
    context.localizedReason = String(cString: reason)
    return context
}

private final class Reply: @unchecked Sendable {
    let done = DispatchSemaphore(value: 0)
    var verified = false
}

// Called off the UI thread by the desktop binding. Every operation gets its
// own context. There is no shared "recently authenticated" interval.
@_cdecl("dingVerify")
func verify(_ reason: UnsafePointer<CChar>) -> Bool {
    autoreleasepool {
        guard let auth = context(reason) else { return false }
        defer { auth.invalidate() }
        let reply = Reply()
        auth.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: auth.localizedReason) { ok, _ in
            reply.verified = ok
            reply.done.signal()
        }
        return reply.done.wait(timeout: .now() + 120) == .success && reply.verified
    }
}

// Ad-hoc signed apps have no data-protection keychain entitlement. Store only
// ciphertext and the Secure Enclave's opaque hardware-bound key representation
// in the login keychain. The Enclave itself enforces user presence.
struct Shortcut: Codable {
    let hardwareKey: Data
    let peer: Data
    let ciphertext: Data

    private static func wrappingKey(_ key: SecureEnclave.P256.KeyAgreement.PrivateKey,
                                    _ peer: Data) throws -> SymmetricKey {
        let shared = try key.sharedSecretFromKeyAgreement(with: P256.KeyAgreement.PublicKey(rawRepresentation: peer))
        return shared.hkdfDerivedSymmetricKey(
            using: SHA256.self,
            salt: peer,
            sharedInfo: Data("DING-SSH/quick-unlock/v1".utf8),
            outputByteCount: 32)
    }

    init(_ secret: Data, context: LAContext) throws {
        guard let acl = SecAccessControlCreateWithFlags(
            nil, kSecAttrAccessibleWhenUnlockedThisDeviceOnly, [.privateKeyUsage, .userPresence], nil)
        else { throw CryptoKitError.incorrectParameterSize }
        let key = try SecureEnclave.P256.KeyAgreement.PrivateKey(accessControl: acl, authenticationContext: context)
        hardwareKey = key.dataRepresentation
        peer = P256.KeyAgreement.PrivateKey().publicKey.rawRepresentation
        let wrapping = try Self.wrappingKey(key, peer)
        guard let combined = try AES.GCM.seal(secret, using: wrapping).combined else {
            throw CryptoKitError.authenticationFailure
        }
        ciphertext = combined
    }

    func open(context: LAContext) throws -> Data {
        let key = try SecureEnclave.P256.KeyAgreement.PrivateKey(
            dataRepresentation: hardwareKey, authenticationContext: context)
        let wrapping = try Self.wrappingKey(key, peer)
        return try AES.GCM.open(AES.GCM.SealedBox(combined: ciphertext), using: wrapping)
    }
}

@_cdecl("dingStore")
func store(_ input: UnsafePointer<UInt8>, _ reason: UnsafePointer<CChar>) -> Bool {
    autoreleasepool {
        guard let auth = context(reason) else { return false }
        defer { auth.invalidate() }
        var secret = Data(bytes: input, count: 32)
        defer { secret.resetBytes(in: 0..<secret.count) }
        guard let shortcut = try? Shortcut(secret, context: auth),
              let encoded = try? JSONEncoder().encode(shortcut) else { return false }
        let update = [kSecValueData as String: encoded]
        let status = SecItemAdd(item.merging(update) { _, value in value } as CFDictionary, nil)
        if status == errSecDuplicateItem {
            return SecItemUpdate(item as CFDictionary, update as CFDictionary) == errSecSuccess
        }
        return status == errSecSuccess
    }
}

@_cdecl("dingLoad")
func load(_ out: UnsafeMutablePointer<UInt8>, _ reason: UnsafePointer<CChar>) -> Bool {
    autoreleasepool {
        guard let auth = context(reason) else { return false }
        defer { auth.invalidate() }
        var request = item
        request[kSecReturnData as String] = true
        var result: CFTypeRef?
        guard SecItemCopyMatching(request as CFDictionary, &result) == errSecSuccess,
              let encoded = result as? Data, encoded.count <= 8192,
              let shortcut = try? JSONDecoder().decode(Shortcut.self, from: encoded),
              var secret = try? shortcut.open(context: auth) else { return false }
        defer { secret.resetBytes(in: 0..<secret.count) }
        guard secret.count == 32 else { return false }
        secret.copyBytes(to: out, count: secret.count)
        return true
    }
}

@_cdecl("dingRemove")
func remove() -> Bool {
    autoreleasepool {
        // Password recovery revokes the shortcut before asking us to clean it
        // up. Cleanup must never turn into a second sign-in prompt.
        let auth = LAContext()
        auth.interactionNotAllowed = true
        var request = item
        request[kSecUseAuthenticationContext as String] = auth
        let status = SecItemDelete(request as CFDictionary)
        return status == errSecSuccess || status == errSecItemNotFound
    }
}
