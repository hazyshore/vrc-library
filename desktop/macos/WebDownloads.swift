import AppKit
import WebKit

@MainActor
final class WebDownloads: NSObject, WKDownloadDelegate {
    private struct Pending {
        let directory: URL
        let file: URL
    }

    private var pending: [ObjectIdentifier: Pending] = [:]
    var report: ((String) -> Void)?

    private func downloadsFolder() throws -> URL {
        try FileManager.default.url(for: .downloadsDirectory, in: .userDomainMask, appropriateFor: nil, create: true)
    }

    func reveal() {
        do { NSWorkspace.shared.open(try downloadsFolder()) }
        catch { report?(error.localizedDescription) }
    }

    func cleanUp() {
        for entry in pending.values { try? FileManager.default.removeItem(at: entry.directory) }
        pending.removeAll()
    }

    func download(_ download: WKDownload, decideDestinationUsing response: URLResponse, suggestedFilename: String,
                  completionHandler: @escaping @MainActor @Sendable (URL?) -> Void) {
        do {
            let manager = FileManager.default
            let folder = try downloadsFolder()
            let directory = folder.appendingPathComponent(".vrc-download-" + UUID().uuidString, isDirectory: true)
            try manager.createDirectory(at: directory, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
            let name = (suggestedFilename as NSString).lastPathComponent
                .components(separatedBy: .controlCharacters).joined()
            let file = directory.appendingPathComponent(["", ".", "..", "/"].contains(name) ? "素材下载" : name)
            pending[ObjectIdentifier(download)] = Pending(directory: directory, file: file)
            completionHandler(file)
        } catch {
            completionHandler(nil)
            report?("无法保存到下载文件夹。\(error.localizedDescription)")
        }
    }

    func downloadDidFinish(_ download: WKDownload) {
        guard let entry = pending.removeValue(forKey: ObjectIdentifier(download)) else { return }
        let manager = FileManager.default
        do {
            let folder = entry.directory.deletingLastPathComponent()
            var destination = folder.appendingPathComponent(entry.file.lastPathComponent)
            let stem = entry.file.deletingPathExtension().lastPathComponent
            let ext = entry.file.pathExtension
            var number = 2
            while manager.fileExists(atPath: destination.path) {
                destination = folder.appendingPathComponent("\(stem) (\(number))")
                if !ext.isEmpty { destination.appendPathExtension(ext) }
                number += 1
            }
            try manager.moveItem(at: entry.file, to: destination)
            try? manager.removeItem(at: entry.directory)
        } catch {
            report?("文件已下载，但未能移到下载目录。可以从下方路径取回文件。\n\(entry.file.path)\n\(error.localizedDescription)")
        }
    }

    func download(_ download: WKDownload, didFailWithError error: Error, resumeData: Data?) {
        guard let entry = pending.removeValue(forKey: ObjectIdentifier(download)) else { return }
        try? FileManager.default.removeItem(at: entry.directory)
        report?("下载失败。\(error.localizedDescription)")
    }
}
