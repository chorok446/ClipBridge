package kr.clipbridge;

import java.io.*;
import java.net.*;
import java.nio.charset.StandardCharsets;
import java.security.*;
import java.security.cert.*;
import javax.net.ssl.*;

// Independent of Android, so the identical TLS and framing path can run on a JVM.
final class Wire {
    // Shared only by the send and watch calls of one automation session.
    // Closing old watches lets the next session subscribe immediately.
    static final class Calls {
        private final java.util.Set<Socket> sockets = new java.util.HashSet<>();
        private volatile boolean stopped;
        synchronized void add(Socket s) throws IOException {
            if (stopped) throw new InterruptedIOException();
            sockets.add(s);
        }
        synchronized void remove(Socket s) { sockets.remove(s); }
        synchronized void cancel() {
            stopped = true;
            Socket[] pending = sockets.toArray(new Socket[0]);
            if (pending.length != 0) new Thread(() -> {
                for (Socket s : pending) try { s.close(); } catch (IOException ignored) {}
            }, "ClipBridge-close").start();
        }
    }
    static final class Result {
        final String response, pin;
        Result(String response,String pin){this.response=response;this.pin=pin;}
    }
    private static String fingerprint(byte[] certificate) throws GeneralSecurityException {
        byte[] bytes=MessageDigest.getInstance("SHA-256").digest(certificate);
        String alphabet="ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
        StringBuilder out=new StringBuilder();
        int bits=0, acc=0;
        for(byte b:bytes){
            acc=(acc<<8)|(b&255);
            bits+=8;
            while(bits>=5){bits-=5;out.append(alphabet.charAt((acc>>bits)&31));}
        }
        if(bits>0)out.append(alphabet.charAt((acc<<(5-bits))&31));
        return out.toString();
    }
    static Result exchange(String host,int port,String expected,boolean pairing,String json) throws Exception {
        return exchange(host,port,expected,pairing,json,false,new Calls());
    }
    static Result exchange(String host,int port,String expected,boolean pairing,String json,boolean watch,Calls calls) throws Exception {
        return exchange(host,port,expected,pairing,json,watch,calls,null);
    }
    private static String readFrame(DataInputStream in) throws IOException {
        int size=in.readInt();
        if(size<2 || size>524288)throw new IOException();
        byte[] data=new byte[size];in.readFully(data);
        return new String(data,StandardCharsets.UTF_8);
    }
    static Result exchange(String host,int port,String expected,boolean pairing,String json,boolean watch,Calls calls,byte[] image) throws Exception {
        if(!host.matches("[0-9]{1,3}(\\.[0-9]{1,3}){3}")) throw new IOException("IP");
        InetAddress ip=InetAddress.getByName(host);
        if(!(ip instanceof Inet4Address) || !(ip.isSiteLocalAddress() || ip.isLoopbackAddress()))throw new IOException("IP");
        if(expected.length()!=(pairing?16:52))throw new CertificateException();
        final String[] full=new String[1];
        X509TrustManager trust=new X509TrustManager(){
            public X509Certificate[] getAcceptedIssuers(){return new X509Certificate[0];}
            public void checkClientTrusted(X509Certificate[] c,String type) throws CertificateException{throw new CertificateException();}
            public void checkServerTrusted(X509Certificate[] chain,String type) throws CertificateException{
                if(chain==null || chain.length!=1)throw new CertificateException();
                try{
                    String actual=fingerprint(chain[0].getEncoded());
                    if(!actual.startsWith(expected)) throw new CertificateException("pin");
                    full[0]=actual;
                }catch(GeneralSecurityException e){throw new CertificateException(e);}
            }
        };
        SSLContext context=SSLContext.getInstance("TLS");
        context.init(null,new TrustManager[]{trust},null);
        SSLSocket s=(SSLSocket)context.getSocketFactory().createSocket();
        try(s){
            calls.add(s);
            s.setEnabledProtocols(new String[]{"TLSv1.3"});
            s.connect(new InetSocketAddress(ip,port),4000);
            s.setSoTimeout(5000);
            s.startHandshake();
            if(full[0]==null)throw new CertificateException();
            // The hub can hold a watch request for 18 seconds.
            if(watch)s.setSoTimeout(25000);
            if(calls.stopped)throw new InterruptedIOException();
            DataOutputStream out=new DataOutputStream(s.getOutputStream());
            byte[] body=json.getBytes(StandardCharsets.UTF_8);
            out.writeInt(body.length);out.write(body);out.flush();
            DataInputStream in=new DataInputStream(s.getInputStream());
            if (image!=null) {
                String ack=readFrame(in);
                if (!"{\"ready\":true}".equals(ack)) return new Result(ack,full[0]);
                if (calls.stopped) throw new InterruptedIOException();
                s.setSoTimeout(35000);
                out.write(image);out.flush();
            }
            return new Result(readFrame(in),full[0]);
        } finally { calls.remove(s); }
    }
}
