#include "llama.h"

#include <algorithm>
#include <cctype>
#include <cstdio>
#include <cstdlib>
#include <filesystem>
#include <iomanip>
#include <iostream>
#include <sstream>
#include <string>
#include <thread>
#include <unordered_set>
#include <vector>

#ifdef _WIN32
#include <windows.h>
#endif

namespace fs = std::filesystem;

static const char* ALPACA_VERSION = "0.1.0-static";

struct Candidate {
    std::string name;
    std::string path;
    uintmax_t size;
};

static std::string to_lower(std::string s) {
    for (char& c : s) {
        c = static_cast<char>(std::tolower(static_cast<unsigned char>(c)));
    }
    return s;
}

static std::string trim(const std::string& s) {
    size_t start = s.find_first_not_of(" \t\r\n");
    if (start == std::string::npos) return "";
    size_t end = s.find_last_not_of(" \t\r\n");
    return s.substr(start, end - start + 1);
}

static std::string human_size(uintmax_t bytes) {
    const double kb = 1024.0;
    const double mb = kb * 1024.0;
    const double gb = mb * 1024.0;
    std::ostringstream oss;
    oss << std::fixed;
    if (bytes >= static_cast<uintmax_t>(gb)) {
        oss << std::setprecision(2) << (bytes / gb) << " GB";
    } else if (bytes >= static_cast<uintmax_t>(mb)) {
        oss << std::setprecision(1) << (bytes / mb) << " MB";
    } else if (bytes >= static_cast<uintmax_t>(kb)) {
        oss << std::setprecision(1) << (bytes / kb) << " KB";
    } else {
        oss << bytes << " B";
    }
    return oss.str();
}

static std::string get_exe_dir(const char* argv0) {
#ifdef _WIN32
    char buf[MAX_PATH];
    DWORD len = GetModuleFileNameA(nullptr, buf, MAX_PATH);
    if (len > 0 && len < MAX_PATH) {
        return fs::path(std::string(buf, len)).parent_path().string();
    }
#endif
    if (argv0 && *argv0) {
        std::error_code ec;
        fs::path p = fs::weakly_canonical(fs::path(argv0), ec);
        if (!ec && p.has_parent_path()) return p.parent_path().string();
    }
    return "";
}

static std::vector<Candidate> discover_models(const std::string& exe_dir, const std::string& cwd) {
    std::vector<Candidate> out;
    std::unordered_set<std::string> seen;

    std::vector<std::string> base_dirs;
    if (!cwd.empty()) base_dirs.push_back(cwd);
    if (!exe_dir.empty() && exe_dir != cwd) base_dirs.push_back(exe_dir);

    for (const auto& base : base_dirs) {
        std::vector<fs::path> search = {fs::path(base), fs::path(base) / "models"};
        for (const auto& dir : search) {
            std::error_code ec;
            if (!fs::exists(dir, ec) || !fs::is_directory(dir, ec)) continue;
            for (const auto& entry : fs::directory_iterator(dir, ec)) {
                if (!entry.is_regular_file(ec)) continue;
                fs::path p = entry.path();
                if (to_lower(p.extension().string()) != ".gguf") continue;
                fs::path abs = fs::weakly_canonical(p, ec);
                std::string abs_str = ec ? p.string() : abs.string();
                if (!seen.insert(abs_str).second) continue;
                uintmax_t sz = entry.file_size(ec);
                out.push_back({p.filename().string(), abs_str, ec ? 0 : sz});
            }
        }
    }

    std::sort(out.begin(), out.end(), [](const Candidate& a, const Candidate& b) {
        return to_lower(a.name) < to_lower(b.name);
    });
    return out;
}

static std::vector<Candidate> match_models(const std::vector<Candidate>& candidates, const std::string& query) {
    std::istringstream iss(to_lower(query));
    std::vector<std::string> tokens;
    std::string tok;
    while (iss >> tok) tokens.push_back(tok);
    if (tokens.empty()) return candidates;

    std::vector<Candidate> matched;
    for (const auto& c : candidates) {
        std::string lower = to_lower(c.name);
        bool ok = true;
        for (const auto& t : tokens) {
            if (lower.find(t) == std::string::npos) {
                ok = false;
                break;
            }
        }
        if (ok) matched.push_back(c);
    }
    return matched;
}

static std::string pick_model(const std::string& explicit_arg, const std::string& exe_dir, const std::string& cwd, std::string& err_msg) {
    if (!explicit_arg.empty()) {
        std::error_code ec;
        if (fs::exists(explicit_arg, ec) && fs::is_regular_file(explicit_arg, ec)) {
            return explicit_arg;
        }
    }

    auto candidates = discover_models(exe_dir, cwd);
    if (!explicit_arg.empty()) {
        candidates = match_models(candidates, explicit_arg);
        if (candidates.empty()) {
            err_msg = "No .gguf model matching \"" + explicit_arg + "\" found in " + (cwd.empty() ? exe_dir : cwd);
            return "";
        }
    }

    if (candidates.empty()) {
        err_msg = "No .gguf model found in " + (cwd.empty() ? exe_dir : cwd) +
                  "\n\nCopy any .gguf model file into the same folder as alpaca.exe and run it again.";
        return "";
    }
    if (candidates.size() == 1) {
        return candidates[0].path;
    }

    std::cout << "Multiple models found:\n";
    for (size_t i = 0; i < candidates.size(); ++i) {
        std::cout << "  " << (i + 1) << ") " << candidates[i].name << " (" << human_size(candidates[i].size) << ")\n";
    }
    while (true) {
        std::cout << "Select a model [1-" << candidates.size() << "]: " << std::flush;
        std::string line;
        if (!std::getline(std::cin, line)) {
            err_msg = "No model selected.";
            return "";
        }
        try {
            size_t idx = std::stoul(trim(line));
            if (idx >= 1 && idx <= candidates.size()) {
                return candidates[idx - 1].path;
            }
        } catch (...) {}
        std::cout << "Please enter a number between 1 and " << candidates.size() << ".\n";
    }
}

static void quiet_log(enum ggml_log_level level, const char* text, void*) {
    if (level >= GGML_LOG_LEVEL_ERROR && text) {
        std::cerr << text;
    }
}

static void print_usage() {
    std::cout << "Alpaca " << ALPACA_VERSION << " - Portable offline terminal AI chat\n\n"
              << "Usage:\n"
              << "  alpaca [flags]                   Auto-detect .gguf model in folder\n"
              << "  alpaca run <name or path>        Start chat matching a model name (e.g. 'alpaca run qwen 3.8')\n"
              << "  alpaca list                      List .gguf models in this folder\n\n"
              << "Flags:\n"
              << "  --ctx N        Context window size (default 8192)\n"
              << "  --threads N    CPU threads (0 = auto)\n"
              << "  --temp F       Sampling temperature (default 0.7)\n"
              << "  --system TEXT  Initial system prompt\n"
              << "  --version      Print version and exit\n";
}

struct ChatTurn {
    std::string role;
    std::string content;
};

static std::string format_chat(const llama_model* model, const std::vector<ChatTurn>& msgs) {
    const char* tmpl = llama_model_chat_template(model, nullptr);
    std::vector<llama_chat_message> c_msgs;
    c_msgs.reserve(msgs.size());
    for (const auto& m : msgs) {
        c_msgs.push_back({m.role.c_str(), m.content.c_str()});
    }

    int32_t needed = llama_chat_apply_template(tmpl, c_msgs.data(), c_msgs.size(), true, nullptr, 0);
    if (needed < 0) {
        // Fallback plain ChatML if model lacks a template.
        std::ostringstream oss;
        for (const auto& m : msgs) {
            oss << "<|im_start|>" << m.role << "\n" << m.content << "<|im_end|>\n";
        }
        oss << "<|im_start|>assistant\n";
        return oss.str();
    }
    std::string buf(static_cast<size_t>(needed) + 1, '\0');
    int32_t written = llama_chat_apply_template(tmpl, c_msgs.data(), c_msgs.size(), true, buf.data(), static_cast<int32_t>(buf.size()));
    if (written < 0) written = 0;
    buf.resize(static_cast<size_t>(written));
    return buf;
}

int main(int argc, char** argv) {
#ifdef _WIN32
    SetConsoleOutputCP(CP_UTF8);
    SetConsoleCP(CP_UTF8);
#endif

    int n_ctx = 8192;
    int n_threads = 0;
    float temp = 0.7f;
    std::string system_prompt;
    std::vector<std::string> pos_args;

    for (int i = 1; i < argc; ++i) {
        std::string arg = argv[i];
        if (arg == "--version" || arg == "-version") {
            std::cout << "alpaca " << ALPACA_VERSION << "\n";
            return 0;
        } else if (arg == "--help" || arg == "-h" || arg == "-help") {
            print_usage();
            return 0;
        } else if ((arg == "--ctx" || arg == "-ctx") && i + 1 < argc) {
            n_ctx = std::atoi(argv[++i]);
        } else if ((arg == "--threads" || arg == "-threads") && i + 1 < argc) {
            n_threads = std::atoi(argv[++i]);
        } else if ((arg == "--temp" || arg == "-temp") && i + 1 < argc) {
            temp = static_cast<float>(std::atof(argv[++i]));
        } else if ((arg == "--system" || arg == "-system") && i + 1 < argc) {
            system_prompt = argv[++i];
        } else {
            pos_args.push_back(arg);
        }
    }

    std::string exe_dir = get_exe_dir(argc > 0 ? argv[0] : nullptr);
    std::error_code ec;
    std::string cwd = fs::current_path(ec).string();

    std::string explicit_query;
    if (!pos_args.empty()) {
        std::string first = to_lower(pos_args[0]);
        if (first == "list" || first == "ls") {
            auto models = discover_models(exe_dir, cwd);
            if (models.empty()) {
                std::cout << "No .gguf models found in " << (cwd.empty() ? exe_dir : cwd) << "\n";
                return 0;
            }
            for (const auto& m : models) {
                std::cout << std::left << std::setw(40) << m.name << std::right << std::setw(10) << human_size(m.size) << "\n";
            }
            return 0;
        } else if (first == "run") {
            for (size_t i = 1; i < pos_args.size(); ++i) {
                if (!explicit_query.empty()) explicit_query += " ";
                explicit_query += pos_args[i];
            }
        } else {
            for (size_t i = 0; i < pos_args.size(); ++i) {
                if (!explicit_query.empty()) explicit_query += " ";
                explicit_query += pos_args[i];
            }
        }
    }

    std::string err_msg;
    std::string model_path = pick_model(explicit_query, exe_dir, cwd, err_msg);
    if (model_path.empty()) {
        std::cerr << "\nError: " << err_msg << "\n";
        if (pos_args.empty()) {
            std::cout << "\nPress Enter to exit...";
            std::string dummy;
            std::getline(std::cin, dummy);
        }
        return 1;
    }

    std::cout << "Loading " << fs::path(model_path).filename().string() << "...\n" << std::flush;

    llama_log_set(quiet_log, nullptr);
    llama_backend_init();

    llama_model_params mparams = llama_model_default_params();
    llama_model* model = llama_model_load_from_file(model_path.c_str(), mparams);
    if (!model) {
        std::cerr << "\nError: failed to load model " << model_path << "\n";
        llama_backend_free();
        if (pos_args.empty()) {
            std::cout << "\nPress Enter to exit...";
            std::string dummy;
            std::getline(std::cin, dummy);
        }
        return 1;
    }

    if (n_threads <= 0) {
        unsigned int hw = std::thread::hardware_concurrency();
        n_threads = hw > 2 ? static_cast<int>(hw / 2) : (hw > 0 ? static_cast<int>(hw) : 2);
    }

    llama_context_params cparams = llama_context_default_params();
    cparams.n_ctx = static_cast<uint32_t>(n_ctx);
    cparams.n_batch = 512;
    cparams.n_threads = n_threads;
    cparams.n_threads_batch = n_threads;

    llama_context* ctx = llama_init_from_model(model, cparams);
    if (!ctx) {
        std::cerr << "\nError: failed to create llama context\n";
        llama_model_free(model);
        llama_backend_free();
        return 1;
    }

    const llama_vocab* vocab = llama_model_get_vocab(model);

    auto sparams = llama_sampler_chain_default_params();
    llama_sampler* sampler = llama_sampler_chain_init(sparams);
    llama_sampler_chain_add(sampler, llama_sampler_init_penalties(64, 1.1f, 0.0f, 0.0f));
    llama_sampler_chain_add(sampler, llama_sampler_init_top_k(40));
    llama_sampler_chain_add(sampler, llama_sampler_init_top_p(0.95f, 1));
    llama_sampler_chain_add(sampler, llama_sampler_init_min_p(0.05f, 1));
    llama_sampler_chain_add(sampler, llama_sampler_init_temp(temp));
    llama_sampler_chain_add(sampler, llama_sampler_init_dist(LLAMA_DEFAULT_SEED));

    std::cout << "\nAlpaca " << ALPACA_VERSION << " ready (model: "
              << fs::path(model_path).filename().string() << ", ctx: " << n_ctx << ")\n";
    std::cout << "Type your message and press Enter. Commands: /context, /clear, /system, /help, /exit\n";
    std::cout << std::string(60, '-') << "\n";

    std::vector<ChatTurn> history;
    int last_prompt_tokens = 0;

    while (true) {
        std::cout << "\nYou > " << std::flush;
        std::string input;
        if (!std::getline(std::cin, input)) {
            std::cout << "\nBye!\n";
            break;
        }
        input = trim(input);
        if (input.empty()) continue;

        if (input[0] == '/') {
            std::istringstream iss(input);
            std::string cmd;
            iss >> cmd;
            std::string cmd_low = to_lower(cmd);
            if (cmd_low == "/exit" || cmd_low == "/quit" || cmd_low == "/q") {
                std::cout << "Bye!\n";
                break;
            } else if (cmd_low == "/clear" || cmd_low == "/reset") {
                history.clear();
                last_prompt_tokens = 0;
                std::cout << "[Conversation cleared]\n";
                continue;
            } else if (cmd_low == "/context" || cmd_low == "/ctx") {
                int reserve = std::clamp(n_ctx / 4, 256, 1024);
                std::cout << "[Context: " << last_prompt_tokens << " / " << n_ctx
                          << " tokens (reply reserve: " << reserve << "), "
                          << (history.size() / 2) << " turns]\n";
                continue;
            } else if (cmd_low == "/system") {
                std::string arg = trim(input.substr(cmd.size()));
                if (arg.empty()) {
                    if (system_prompt.empty()) {
                        std::cout << "[No system prompt set. Usage: /system You are a helpful assistant.]\n";
                    } else {
                        std::cout << "[System prompt: " << system_prompt << "]\n";
                    }
                } else if (to_lower(arg) == "clear") {
                    system_prompt.clear();
                    std::cout << "[System prompt cleared]\n";
                } else {
                    system_prompt = arg;
                    std::cout << "[System prompt updated]\n";
                }
                continue;
            } else if (cmd_low == "/help" || cmd_low == "/?") {
                std::cout << "Commands:\n"
                          << "  /context          Show context window usage\n"
                          << "  /clear            Clear conversation history\n"
                          << "  /system <text>    Set a system prompt ('/system clear' to remove)\n"
                          << "  /exit             Quit Alpaca\n";
                continue;
            }
        }

        const int reserve_tokens = std::clamp(n_ctx / 4, 256, 1024);
        const int prompt_budget = std::max(128, n_ctx - reserve_tokens);

        std::vector<llama_token> tokens;
        while (true) {
            std::vector<ChatTurn> turns;
            if (!system_prompt.empty()) {
                turns.push_back({"system", system_prompt});
            }
            for (const auto& h : history) turns.push_back(h);
            turns.push_back({"user", input});

            std::string prompt = format_chat(model, turns);
            int n_prompt = -llama_tokenize(vocab, prompt.c_str(), static_cast<int32_t>(prompt.size()), nullptr, 0, true, true);
            if (n_prompt <= 0) {
                tokens.clear();
                break;
            }
            tokens.resize(static_cast<size_t>(n_prompt));
            if (llama_tokenize(vocab, prompt.c_str(), static_cast<int32_t>(prompt.size()), tokens.data(), static_cast<int32_t>(tokens.size()), true, true) < 0) {
                tokens.clear();
                break;
            }
            if (static_cast<int>(tokens.size()) <= prompt_budget || history.size() < 2) {
                break;
            }
            // Slide context window by dropping the oldest user/assistant pair.
            history.erase(history.begin(), history.begin() + 2);
        }

        if (tokens.empty()) {
            std::cerr << "\n[Error: failed to tokenize prompt]\n";
            continue;
        }
        last_prompt_tokens = static_cast<int>(tokens.size());

        // Clear KV cache and reset sampler for clean multi-turn evaluation.
        llama_memory_clear(llama_get_memory(ctx), true);
        llama_sampler_reset(sampler);

        std::cout << "\nAlpaca > " << std::flush;
        std::string reply;

        // Evaluate prompt in chunks of n_batch (512).
        const int32_t batch_cap = 512;
        bool decode_ok = true;
        for (size_t offset = 0; offset < tokens.size(); offset += batch_cap) {
            int32_t count = static_cast<int32_t>(std::min<size_t>(batch_cap, tokens.size() - offset));
            llama_batch batch = llama_batch_get_one(tokens.data() + offset, count);
            if (llama_decode(ctx, batch) != 0) {
                decode_ok = false;
                break;
            }
        }
        if (!decode_ok) {
            std::cerr << "\n[Error: failed to decode prompt]\n";
            continue;
        }

        int max_gen = std::max(1, n_ctx - static_cast<int>(tokens.size()) - 1);
        for (int gen = 0; gen < max_gen; ++gen) {
            llama_token tok = llama_sampler_sample(sampler, ctx, -1);
            if (llama_vocab_is_eog(vocab, tok)) {
                break;
            }

            char piece[256];
            int n = llama_token_to_piece(vocab, tok, piece, sizeof(piece), 0, true);
            if (n > 0) {
                std::string s(piece, static_cast<size_t>(n));
                std::cout << s << std::flush;
                reply += s;
            }

            llama_batch next_batch = llama_batch_get_one(&tok, 1);
            if (llama_decode(ctx, next_batch) != 0) {
                break;
            }
        }
        std::cout << "\n";

        history.push_back({"user", input});
        history.push_back({"assistant", reply});
    }

    llama_sampler_free(sampler);
    llama_free(ctx);
    llama_model_free(model);
    llama_backend_free();
    return 0;
}
