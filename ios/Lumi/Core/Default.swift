import Foundation

/*
 * `@Default<…>` on a Codable property: a key the server omits (or sends as
 * null) decodes to a default instead of failing the whole object. The
 * Android app gets this from kotlinx.serialization defaults; Swift's
 * synthesized Codable has no such thing, and an older or newer backend
 * must never crash the app over a missing key.
 */
protocol DefaultValueProvider {
    associatedtype Value: Codable
    static var defaultValue: Value { get }
}

@propertyWrapper
struct Default<Provider: DefaultValueProvider>: Codable {
    var wrappedValue: Provider.Value

    init(wrappedValue: Provider.Value) { self.wrappedValue = wrappedValue }

    init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        wrappedValue = (try? container.decode(Provider.Value.self)) ?? Provider.defaultValue
    }

    func encode(to encoder: Encoder) throws {
        try wrappedValue.encode(to: encoder)
    }
}

extension Default: Equatable where Provider.Value: Equatable {}
extension Default: Hashable where Provider.Value: Hashable {}

extension KeyedDecodingContainer {
    /// A missing key yields the default rather than an error.
    func decode<P: DefaultValueProvider>(_ type: Default<P>.Type, forKey key: Key) throws -> Default<P> {
        (try? decodeIfPresent(type, forKey: key)) ?? Default(wrappedValue: P.defaultValue)
    }
}

enum EmptyString: DefaultValueProvider { static let defaultValue = "" }
enum Zero: DefaultValueProvider { static let defaultValue: Int = 0 }
enum ZeroDouble: DefaultValueProvider { static let defaultValue: Double = 0 }
enum False: DefaultValueProvider { static let defaultValue = false }
enum True: DefaultValueProvider { static let defaultValue = true }
enum ZeroString: DefaultValueProvider { static let defaultValue = "0" }
enum BuyerName: DefaultValueProvider { static let defaultValue = "Покупатель" }
enum Draft: DefaultValueProvider { static let defaultValue = "draft" }
enum Popular: DefaultValueProvider { static let defaultValue = "popular" }
enum Morning: DefaultValueProvider { static let defaultValue = "morning" }
enum Mid: DefaultValueProvider { static let defaultValue = "mid" }
enum One: DefaultValueProvider { static let defaultValue: Int = 1 }
enum FiveZeros: DefaultValueProvider { static let defaultValue: [Int] = [0, 0, 0, 0, 0] }
enum EmptyList<Element: Codable & Hashable>: DefaultValueProvider { static var defaultValue: [Element] { [] } }

/// Any JSON value, for the few places the server sends an open object.
enum JSONValue: Codable, Hashable {
    case string(String), number(Double), bool(Bool), null
    case array([JSONValue]), object([String: JSONValue])

    init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if c.decodeNil() { self = .null }
        else if let b = try? c.decode(Bool.self) { self = .bool(b) }
        else if let n = try? c.decode(Double.self) { self = .number(n) }
        else if let s = try? c.decode(String.self) { self = .string(s) }
        else if let a = try? c.decode([JSONValue].self) { self = .array(a) }
        else { self = .object(try c.decode([String: JSONValue].self)) }
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .string(let s): try c.encode(s)
        case .number(let n): try c.encode(n)
        case .bool(let b): try c.encode(b)
        case .null: try c.encodeNil()
        case .array(let a): try c.encode(a)
        case .object(let o): try c.encode(o)
        }
    }
}
