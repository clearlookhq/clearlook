using System;
using System.Collections;
using System.Collections.Generic;
using System.Globalization;
using System.Text;

namespace ClearlookSdk
{
    /// <summary>
    /// The little JSON the native bridges and the C# side pass each other. Unity's JsonUtility can't
    /// read dictionaries, and the package takes no other dependency. Never throws: bad text is null.
    /// </summary>
    internal static class Json
    {
        public static object Parse(string s)
        {
            if (string.IsNullOrEmpty(s)) return null;
            try
            {
                int i = 0;
                var v = Value(s, ref i);
                return v;
            }
            catch (Exception)
            {
                return null;
            }
        }

        static void Space(string s, ref int i)
        {
            while (i < s.Length && char.IsWhiteSpace(s[i])) i++;
        }

        static object Value(string s, ref int i)
        {
            Space(s, ref i);
            if (i >= s.Length) throw new FormatException("end");
            char c = s[i];
            if (c == '{')
            {
                var o = new Dictionary<string, object>();
                i++;
                Space(s, ref i);
                if (s[i] == '}') { i++; return o; }
                while (true)
                {
                    Space(s, ref i);
                    string k = Str(s, ref i);
                    Space(s, ref i);
                    if (s[i++] != ':') throw new FormatException(":");
                    o[k] = Value(s, ref i);
                    Space(s, ref i);
                    if (s[i] == ',') { i++; continue; }
                    if (s[i] == '}') { i++; return o; }
                    throw new FormatException("}");
                }
            }
            if (c == '[')
            {
                var a = new List<object>();
                i++;
                Space(s, ref i);
                if (s[i] == ']') { i++; return a; }
                while (true)
                {
                    a.Add(Value(s, ref i));
                    Space(s, ref i);
                    if (s[i] == ',') { i++; continue; }
                    if (s[i] == ']') { i++; return a; }
                    throw new FormatException("]");
                }
            }
            if (c == '"') return Str(s, ref i);
            if (string.CompareOrdinal(s, i, "true", 0, 4) == 0) { i += 4; return true; }
            if (string.CompareOrdinal(s, i, "false", 0, 5) == 0) { i += 5; return false; }
            if (string.CompareOrdinal(s, i, "null", 0, 4) == 0) { i += 4; return null; }
            int start = i;
            while (i < s.Length && "+-0123456789.eE".IndexOf(s[i]) >= 0) i++;
            if (start == i) throw new FormatException("value");
            return double.Parse(s.Substring(start, i - start), NumberStyles.Float, CultureInfo.InvariantCulture);
        }

        static string Str(string s, ref int i)
        {
            if (s[i] != '"') throw new FormatException("\"");
            i++;
            var b = new StringBuilder();
            while (true)
            {
                char c = s[i++];
                if (c == '"') return b.ToString();
                if (c != '\\') { b.Append(c); continue; }
                char e = s[i++];
                switch (e)
                {
                    case 'n': b.Append('\n'); break;
                    case 'r': b.Append('\r'); break;
                    case 't': b.Append('\t'); break;
                    case 'b': b.Append('\b'); break;
                    case 'f': b.Append('\f'); break;
                    case 'u':
                        b.Append((char)int.Parse(s.Substring(i, 4), NumberStyles.HexNumber, CultureInfo.InvariantCulture));
                        i += 4;
                        break;
                    default: b.Append(e); break; // \" \\ \/
                }
            }
        }

        public static string Write(object v)
        {
            var b = new StringBuilder();
            Write(b, v, 0);
            return b.ToString();
        }

        static void Write(StringBuilder b, object v, int depth)
        {
            if (depth > 32) { b.Append("null"); return; }
            switch (v)
            {
                case null: b.Append("null"); break;
                case string s: Quote(b, s); break;
                case bool x: b.Append(x ? "true" : "false"); break;
                case char ch: Quote(b, ch.ToString()); break;
                case float f: Number(b, f); break;
                case double d: Number(b, d); break;
                case decimal m: b.Append(m.ToString(CultureInfo.InvariantCulture)); break;
                case Enum en: Quote(b, en.ToString()); break;
                case IConvertible n when n is sbyte || n is byte || n is short || n is ushort || n is int || n is uint || n is long || n is ulong:
                    b.Append(Convert.ToString(n, CultureInfo.InvariantCulture));
                    break;
                case IDictionary dict:
                    b.Append('{');
                    bool first = true;
                    foreach (DictionaryEntry kv in dict)
                    {
                        if (!first) b.Append(',');
                        first = false;
                        Quote(b, Convert.ToString(kv.Key, CultureInfo.InvariantCulture));
                        b.Append(':');
                        Write(b, kv.Value, depth + 1);
                    }
                    b.Append('}');
                    break;
                case IEnumerable list:
                    b.Append('[');
                    bool firstItem = true;
                    foreach (var item in list)
                    {
                        if (!firstItem) b.Append(',');
                        firstItem = false;
                        Write(b, item, depth + 1);
                    }
                    b.Append(']');
                    break;
                default: Quote(b, v.ToString()); break;
            }
        }

        static void Number(StringBuilder b, double d)
        {
            if (double.IsNaN(d) || double.IsInfinity(d)) b.Append("null");
            else b.Append(d.ToString("R", CultureInfo.InvariantCulture));
        }

        static void Quote(StringBuilder b, string s)
        {
            b.Append('"');
            foreach (char c in s)
            {
                switch (c)
                {
                    case '"': b.Append("\\\""); break;
                    case '\\': b.Append("\\\\"); break;
                    case '\n': b.Append("\\n"); break;
                    case '\r': b.Append("\\r"); break;
                    case '\t': b.Append("\\t"); break;
                    default:
                        if (c < 0x20) b.Append("\\u").Append(((int)c).ToString("x4", CultureInfo.InvariantCulture));
                        else b.Append(c);
                        break;
                }
            }
            b.Append('"');
        }

        /* ── the shapes the bridges send ── */

        public static ClearlookLink ToLink(object v)
        {
            if (!(v is Dictionary<string, object> o)) return null;
            if (!(o.TryGetValue("linkId", out var id) && id is string linkId && linkId.Length > 0)) return null;
            var utm = new Dictionary<string, string>();
            if (o.TryGetValue("utm", out var u) && u is Dictionary<string, object> um)
                foreach (var kv in um) utm[kv.Key] = kv.Value == null ? "" : Convert.ToString(kv.Value, CultureInfo.InvariantCulture);
            return new ClearlookLink
            {
                Url = Text(o, "url", ""),
                Path = Text(o, "path", "/"),
                LinkId = linkId,
                Utm = utm,
                Campaign = Text(o, "campaign", ""),
                Deferred = o.TryGetValue("deferred", out var d) && d is bool b && b,
            };
        }

        public static InstallResult ToInstallResult(object v, InstallResult otherwise)
        {
            if (!(v is Dictionary<string, object> o)) return otherwise;
            switch (Text(o, "status", ""))
            {
                case "attributed":
                    var l = o.TryGetValue("link", out var lv) ? ToLink(lv) : null;
                    return l != null ? InstallResult.Attributed(l) : otherwise;
                case "organic": return InstallResult.Organic;
                case "unavailable": return InstallResult.Unavailable(Text(o, "reason", "network"), Text(o, "message", ""));
                default: return otherwise;
            }
        }

        static string Text(Dictionary<string, object> o, string k, string otherwise) =>
            o.TryGetValue(k, out var v) && v != null ? Convert.ToString(v, CultureInfo.InvariantCulture) : otherwise;
    }
}
